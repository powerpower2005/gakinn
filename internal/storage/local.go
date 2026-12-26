// Package storage implements the local file Store and Counter. Writers prepare
// an immutable generation, then replace CURRENT while holding the root lock.
package storage

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/powerpower2005/gakinn/internal/fsutil"
	"github.com/powerpower2005/gakinn/internal/i18n"
	"github.com/powerpower2005/gakinn/internal/record"
)

type Meta struct {
	Seal      string `json:"manifestSHA256,omitempty"`
	Recovery  string `json:"recoveryId,omitempty"`
	Version   int    `json:"storageVersion"`
	StoreID   string `json:"storeId,omitempty"`
	CounterID string `json:"counterId,omitempty"`
	Op        string `json:"operationId"`
}
type root struct {
	Target
	counter bool
}
type snapshot struct {
	layer   *layer
	preview bool
	git     *gitTxn
	path    string
	meta    Meta
}

var generation = regexp.MustCompile(`^[a-f0-9]{32}$`)
var join = filepath.Join

func hash(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }

func randomID() string {
	var b [16]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func (s snapshot) write(path string, v any) error {
	if s.preview {
		return nil
	}
	return fsutil.WriteJSON(join(s.path, path), v)
}

func (r root) access(write, init bool, fn func(snapshot) error) error {
	if r.Type == "git" {
		return r.gitAccess(write, fn)
	}
	if r.Preview {
		write = false
		init = false
	}
	if r.Dir == "" {
		return fmt.Errorf("data directory not configured")
	}
	pointer := join(r.Dir, "CURRENT")
	err := fsutil.Locked(pointer, write, func() error {
		var s snapshot
		b, err := os.ReadFile(pointer)
		if os.IsNotExist(err) && init && write {
			entries, err := os.ReadDir(r.Dir)
			if err != nil {
				return err
			}
			for _, entry := range entries {
				if entry.Name() != "CURRENT.gakinn.lock" {
					return i18n.Errorf("missing CURRENT in nonempty directory %s, recovery required", r.Dir)
				}
			}
			s.meta.Version = 1
			if r.counter {
				s.meta.CounterID = "counter-" + randomID()
			} else {
				s.meta.StoreID = "store-" + randomID()
			}
			if err = r.commit(s, func(snapshot) error { return nil }); err != nil {
				return err
			}
			b, err = os.ReadFile(pointer)
			if err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		id := strings.TrimSpace(string(b))
		if !generation.MatchString(id) {
			return errors.New("invalid CURRENT")
		}
		s.path = join(r.Dir, "generations", id)
		if err := s.read("meta.json", &s.meta); err != nil {
			return err
		}
		if s.meta.Version != 1 && s.meta.Version != 2 {
			return record.Unsupported
		}
		if s.meta.Op != id || (s.meta.CounterID != "") == (s.meta.StoreID != "") || r.counter != (s.meta.CounterID != "") {
			return i18n.Errorf("wrong data directory or corrupt metadata: %s", r.Dir)
		}
		if (s.meta.Version == 2) != (s.meta.Seal != "") {
			return record.Recovery
		}
		if err := s.openLayer(); err != nil {
			return err
		}
		if write || r.Preview {
			if s.meta.Version == 1 && !r.counter {
				if err := s.checkLegacy(); err != nil {
					return err
				}
			}
			if err := r.checkRecovery(s, id); err != nil {
				return err
			}
		}
		return fn(s)
	})
	if err != nil {
		if errors.Is(err, os.ErrNotExist) && !write {
			if _, e := os.Stat(r.Dir); os.IsNotExist(e) {
				return record.NotFound
			}
		}
		var pe *os.PathError
		if errors.As(err, &pe) {
			return i18n.Errorf("%w: %w", record.Storage, err)
		}
	}
	return err
}

// Unchanged files may share inodes. All writes replace a file, never truncate it.
func clone(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		out := join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(out, 0700)
		}
		if !d.Type().IsRegular() {
			return i18n.Errorf("unexpected file in generation: %s", path)
		}
		if os.Link(path, out) == nil {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(out, b, 0600)
	})
}

func (r root) commit(old snapshot, change func(snapshot) error) error {
	id := randomID()
	if r.Preview {
		if err := old.fold(false); err != nil {
			return err
		}
		return change(snapshot{preview: true})
	}
	if old.git != nil {
		return old.git.commit(r, old, change)
	}
	s := snapshot{path: join(r.Dir, "generations", id), meta: old.meta}
	if old.path == "" && r.Recovery != "" {
		s.meta.Recovery = randomID()
	}
	s.meta.Op = id
	if err := os.MkdirAll(filepath.Dir(s.path), 0700); err != nil {
		return err
	}
	if err := os.Mkdir(s.path, 0700); err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			os.RemoveAll(s.path)
		}
	}()
	if err := old.fold(true); err != nil {
		return err
	}
	if old.path != "" && old.layer == nil {
		if err := clone(old.path, s.path); err != nil {
			return err
		}
	}
	if err := change(s); err != nil {
		return err
	}
	if old.path != "" {
		s.meta.Version = 2
		if err := s.seal(old); err != nil {
			return err
		}
	}
	if err := s.write("meta.json", s.meta); err != nil {
		return err
	}
	if err := r.guarded(old, s, old.meta.Op, id, func() error {
		err := fsutil.Write(join(r.Dir, "CURRENT"), []byte(id+"\n"))
		// A failed checkpoint confirmation must never remove the published tree.
		committed = err == nil
		return err
	}); err != nil {
		return err
	}
	// Readers hold shared locks, so no reader can still be using the old tree.
	if old.path != "" && (s.layer == nil || s.layer.Base != old.meta.Op) {
		os.RemoveAll(old.path)
	}
	return nil
}

func Info(dir Target, counter, init bool) (Meta, error) {
	if dir.External != nil {
		if init || !counter {
			return Meta{}, record.Unsupported
		}
		m := Meta{Version: 1}
		e := dir.call("id", params{}, &m)
		if e == nil && strings.TrimSpace(m.CounterID) == "" {
			return Meta{}, record.CounterMismatch
		}
		return m, e
	}
	if dir.Type == "git" && init {
		return initGit(dir)
	}
	var m Meta
	err := (root{dir, counter}).access(init, init, func(s snapshot) error { m = s.meta; return nil })
	return m, err
}

type counterState struct {
	Key string `json:"key"`
	Max uint64 `json:"maxRevision"`
}
type mapping struct {
	Digest   string    `json:"selectionDigest,omitempty"`
	Run      string    `json:"run"`
	Revision uint64    `json:"revision"`
	Issued   time.Time `json:"issuedAt"`
}

func counterKey(project, scope, branch string) string {
	parts := []string{"build", scope, project}
	if scope == "branch" {
		parts = append(parts, branch)
	}
	return pack(parts...)
}
func pack(parts ...string) string {
	var key []byte
	for _, p := range parts {
		key = binary.BigEndian.AppendUint32(key, uint32(len(p)))
		key = append(key, p...)
	}
	return string(key)
}

func Allocate(dir Target, project, scope, branch, run, expected string) (record.Issuer, uint64, error) {
	return allocate(dir, counterKey(project, scope, branch), scope, run, expected, "")
}
func allocate(dir Target, key, scope, run, expected, digest string) (record.Issuer, uint64, error) {
	if dir.External != nil {
		return externalAllocate(dir, key, scope, run, expected, digest)
	}
	r := root{dir, true}
	var issuer record.Issuer
	var rev uint64
	err := r.access(true, expected == "", func(s snapshot) error {
		issuer = record.Issuer{ID: s.meta.CounterID, Type: dir.Type, Scope: scope}
		if s.meta.CounterID == "" {
			return record.CounterMismatch
		}
		if expected != "" && expected != issuer.ID {
			return record.CounterMismatch
		}

		base := join("counters", hash(key))
		statePath := join(base, "state.json")
		runPath := join(base, "runs", hash(run)+".json")
		var state counterState
		if err := s.read(statePath, &state); os.IsNotExist(err) {
			if _, e := os.Stat(join(s.path, base)); !os.IsNotExist(e) {
				return errors.New("missing counter state")
			}
			state.Key = hex.EncodeToString([]byte(key))
		} else if err != nil {
			return err
		} else if state.Key != hex.EncodeToString([]byte(key)) || state.Max == 0 {
			return errors.New("corrupt counter state")
		}
		if run != "" {
			var m mapping
			if err := s.read(runPath, &m); err == nil {
				if m.Run != run || m.Revision == 0 || m.Revision > state.Max {
					return errors.New("corrupt run mapping")
				}
				if m.Digest != digest {
					return i18n.Errorf("%w: different product selection for this run", record.Conflict)
				}
				rev = m.Revision
				return nil
			} else if !os.IsNotExist(err) {
				return err
			}
		}
		rev = state.Max + 1
		if rev == 0 {
			return errors.New("counter overflow")
		}
		state.Max = rev
		return r.commit(s, func(next snapshot) error {
			if err := next.write(statePath, state); err != nil {
				return err
			}
			if run != "" {
				return next.write(runPath, mapping{digest, run, rev, time.Now().UTC()})
			}
			return nil
		})
	})
	if dir.Preview && dir.Type == "local" && errors.Is(err, record.NotFound) && expected == "" {
		return record.Issuer{Type: "local", Scope: scope}, 1, nil
	}
	return issuer, rev, err
}

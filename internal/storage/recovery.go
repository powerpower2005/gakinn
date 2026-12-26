package storage

import (
	"context"
	"encoding/hex"
	"maps"
	"os"
	"path/filepath"
	"strings"

	"github.com/powerpower2005/gakinn/internal/fsutil"
	"github.com/powerpower2005/gakinn/internal/record"
)

type checkpoint struct {
	State      string            `json:"state"`
	Generation uint64            `json:"generation"`
	Meta       Meta              `json:"meta"`
	Previous   string            `json:"previous,omitempty"`
	Point      string            `json:"point"`
	Max        map[string]uint64 `json:"maxRevision"`
}

func (r root) marker() string {
	key := r.Dir
	if r.Type == "git" {
		key = r.Remote + "#" + DataRef
	}
	return join(r.Recovery, hash(key)+".json")
}
func (s snapshot) context() context.Context {
	if s.git != nil {
		return s.git.ctx
	}
	return context.Background()
}
func (r root) checkRecovery(s snapshot, head string) error {
	if r.Recovery == "" && s.meta.Recovery == "" {
		return nil
	}
	if r.Recovery == "" || s.meta.Recovery == "" {
		return record.Recovery
	}
	return fsutil.LockedContext(s.context(), r.marker(), !r.Preview, func() error {
		if s.git != nil {
			tip, e := s.git.tip()
			if e != nil {
				return e
			}
			if head != tip {
				return race
			}
		}
		_, err := r.check(s, head, true)
		return err
	})
}
func (r root) check(s snapshot, head string, validateCounters bool) (checkpoint, error) {
	var c checkpoint
	err := fsutil.ReadJSON(r.marker(), &c)
	if head == "" && os.IsNotExist(err) {
		return c, nil
	}
	if err != nil || head == "" || c.State == "recovery-required" {
		return c, record.Recovery
	}
	if c.State == "pending" && head == c.Previous {
		return c, record.Recovery
	}
	if c.Meta != s.meta || c.Point != head {
		if r.Preview {
			return c, record.Recovery
		}
		c.State = "recovery-required"
		c.Generation++
		if e := fsutil.WriteJSON(r.marker(), c); e != nil {
			return c, e
		}
		return c, record.Recovery
	}
	// Git commits modify a private checkout in place. Validate its preimage
	// during checkRecovery, before the first mutation, not after staging.
	if validateCounters {
		maxima, e := counterMaxima(s)
		if e != nil || !maps.Equal(maxima, c.Max) {
			return c, record.Recovery
		}
	}
	if c.State == "pending" {
		if r.Preview {
			return c, nil
		}
		c.State = "confirmed"
		c.Generation++
		return c, fsutil.WriteJSON(r.marker(), c)
	}
	if c.State != "confirmed" {
		return c, record.Recovery
	}
	return c, nil
}
func (r root) guarded(old, next snapshot, head, point string, apply func() error) error {
	if r.Recovery == "" && next.meta.Recovery == "" {
		return apply()
	}
	if r.Recovery == "" || next.meta.Recovery == "" {
		return record.Recovery
	}
	return fsutil.LockedContext(old.context(), r.marker(), true, func() error {
		// A second Git writer may have committed while this one prepared its tree.
		if old.git != nil {
			tip, e := old.git.tip()
			if e != nil {
				return e
			}
			if tip != head {
				return race
			}
		}
		c, e := r.check(old, head, old.git == nil)
		if e != nil {
			return e
		}
		maxes, e := counterMaxima(next)
		if e != nil {
			return e
		}
		for k, n := range c.Max {
			if maxes[k] < n {
				return record.Recovery
			}
		}
		c = checkpoint{"pending", c.Generation + 1, next.meta, head, point, maxes}
		if e = fsutil.WriteJSON(r.marker(), c); e != nil {
			return e
		}
		if e = apply(); e != nil {
			return e
		}
		c.State = "confirmed"
		c.Generation++
		if e = r.confirm(c); e != nil {
			return record.Recovery
		}
		return nil
	})
}

func (r root) confirm(c checkpoint) error {
	if r.checkpointWriter != nil {
		return r.checkpointWriter(r.marker(), c)
	}
	return fsutil.WriteJSON(r.marker(), c)
}
func counterMaxima(s snapshot) (map[string]uint64, error) {
	m := map[string]uint64{}
	roots := []string{s.path}
	if s.layer != nil && s.layer.Base != "" {
		roots = append(roots, join(filepath.Dir(s.path), s.layer.Base))
	}
	names := map[string]bool{}
	for _, dir := range roots {
		dirs, err := os.ReadDir(join(dir, "counters"))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, d := range dirs {
			if !d.IsDir() {
				return nil, record.Recovery
			}
			names[d.Name()] = true
		}
	}
	for name := range names {
		var st counterState
		if s.read(join("counters", name, "state.json"), &st) != nil || strings.TrimSpace(st.Key) == "" || st.Max == 0 {
			return nil, record.Recovery
		}
		key, e := hex.DecodeString(st.Key)
		if e != nil || hash(string(key)) != name {
			return nil, record.Recovery
		}
		m[st.Key] = st.Max
	}
	return m, nil
}

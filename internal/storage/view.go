package storage

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/powerpower2005/gakinn/internal/i18n"
	"github.com/powerpower2005/gakinn/internal/record"
)

// View pins one immutable Git commit for a complete controller pass. Methods
// must only be called inside the callback, while the temporary tree exists.
type View struct {
	StoreID, Head string
	s             snapshot
}
type Row struct {
	Version   string
	Published time.Time
	Sequence  uint64
	Latest    bool
}

func WithView(t Target, ancestor string, fn func(View) error) error {
	if t.Type != "git" {
		return fmt.Errorf("controller requires Git Store")
	}
	return (root{t, false}).access(false, false, func(s snapshot) error {
		v := View{s.meta.StoreID, s.git.head, s}
		if e := v.CheckAncestor(ancestor); e != nil {
			return e
		}
		return fn(v)
	})
}

var commitID = regexp.MustCompile(`^([a-f0-9]{40}|[a-f0-9]{64})$`)

func (v View) CheckAncestor(id string) error {
	if id == "" || id == v.Head {
		return nil
	}
	if !commitID.MatchString(id) {
		return record.Recovery
	}
	if _, e := v.s.git.git("merge-base", "--is-ancestor", id, v.Head); e != nil {
		return i18n.Errorf("%w: disconnected Git history", record.Recovery)
	}
	return nil
}
func (v View) At(id string, fn func(View) error) error {
	if id == "" || id == v.Head {
		return fn(v)
	}
	if e := v.CheckAncestor(id); e != nil {
		return e
	}
	dir, e := os.MkdirTemp("", "gakinn-resume-*")
	if e != nil {
		return e
	}
	defer os.RemoveAll(dir)
	s, e := v.s.git.checkout(id, dir)
	if e != nil {
		return e
	}
	if s.meta.StoreID != v.StoreID {
		return record.StoreMismatch
	}
	return fn(View{v.StoreID, id, s})
}
func (v View) Changed(from, kind, name string) (bool, error) {
	if from == "" {
		return true, nil
	}
	if from == v.Head {
		return false, nil
	}
	if e := v.CheckAncestor(from); e != nil {
		return false, e
	}
	path := base(name)
	if kind == "product" {
		path = prod(name)
	}
	diff, e := v.s.git.git("diff", "--name-only", "--no-renames", from, v.Head, "--", filepath.ToSlash(path))
	return diff != "", e
}
func (v View) Record(kind, name, version string) (json.RawMessage, error) {
	if kind == "product" {
		x, e := v.s.product(name, version)
		if e != nil {
			return nil, e
		}
		return json.Marshal(x.Record)
	}
	x, e := v.s.get(name, version)
	if e != nil {
		return nil, e
	}
	return json.Marshal(x.Record)
}
func (v View) Rows(kind, name string) ([]Row, error) { return v.RowsAfter(kind, name, 0) }

// RowsAfter scans only order pages with new publications. Pointers to older
// revisions are outside this delta and are checked again on a full pass.
func (v View) RowsAfter(kind, name string, after uint64) ([]Row, error) {
	var seq uint64
	latestVersions := map[string]bool{}
	if kind == "product" {
		p, e := v.s.productPolicy(name)
		if e != nil {
			return nil, e
		}
		seq = p.Last
		if seq > 0 {
			var x productRef
			if e = v.s.read(join(prod(name), "latest.json"), &x); e != nil {
				return nil, e
			}
			if x.Name != name || x.Sequence == 0 || x.Sequence > seq {
				return nil, record.Storage
			}
			if x.Sequence > after {
				latestVersions[x.Version] = true
			}
		}
	} else {
		p, e := v.s.policy(name)
		if e != nil {
			return nil, e
		}
		seq = p.Last
		files, e := os.ReadDir(join(v.s.path, base(name), "latest"))
		if e != nil && seq > 0 {
			return nil, e
		}
		for _, file := range files {
			var x pointer
			if e = v.s.read(filepath.Join(base(name), "latest", file.Name()), &x); e != nil {
				return nil, e
			}
			if x.Project != name || x.Sequence == 0 || x.Sequence > seq || file.Name() != hash(x.Branch)+".json" {
				return nil, record.Storage
			}
			if x.Sequence > after {
				latestVersions[x.Version] = true
			}
		}
	}
	if seq < after {
		return nil, record.Recovery
	}
	rows := []Row{}
	branches := map[string]bool{}
	for seq > after {
		count := int((seq-1)%256) + 1
		if kind == "product" {
			var a []ProductSummary
			if e := v.s.read(productPage(name, seq), &a); e != nil {
				return nil, e
			}
			if len(a) != count {
				return nil, record.Storage
			}
			for i := count - 1; i >= 0 && seq > after; i-- {
				b := a[i]
				if b.Sequence != seq {
					return nil, record.Storage
				}
				rows = append(rows, Row{b.Version, b.Published, seq, latestVersions[b.Version]})
				delete(latestVersions, b.Version)
				seq--
			}
		} else {
			var a []Summary
			if e := v.s.read(page(name, (seq-1)/256), &a); e != nil {
				return nil, e
			}
			if len(a) != count {
				return nil, record.Storage
			}
			for i := count - 1; i >= 0 && seq > after; i-- {
				b := a[i]
				if b.Sequence != seq {
					return nil, record.Storage
				}
				branches[b.Branch] = branches[b.Branch] || latestVersions[b.Version]
				rows = append(rows, Row{b.Version, b.Published, seq, latestVersions[b.Version]})
				delete(latestVersions, b.Version)
				seq--
			}
		}
	}
	if len(latestVersions) > 0 {
		return nil, record.Storage
	}
	for _, found := range branches {
		if after == 0 && !found {
			return nil, record.Storage
		}
	}
	return rows, nil
}

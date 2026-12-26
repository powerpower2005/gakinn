package storage

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"

	"github.com/powerpower2005/gakinn/internal/fsutil"
	"github.com/powerpower2005/gakinn/internal/i18n"
	"github.com/powerpower2005/gakinn/internal/record"
)

// A generation is either a complete base or one overlay. Before switching
// CURRENT again the previous overlay is folded into the base under the writer
// lock. Every partially folded path is still shadowed by the active overlay.
type layer struct {
	Base    string            `json:"base,omitempty"`
	Changed map[string]string `json:"changed,omitempty"`
	Shards  map[string]string `json:"shards"`
}

const manifestFile = "manifest.json"

func (s snapshot) location(rel string) string {
	key := filepath.ToSlash(rel)
	if s.layer != nil && s.layer.Base != "" && s.layer.Changed[key] == "" && key != "meta.json" && key != manifestFile {
		return join(filepath.Dir(s.path), s.layer.Base, rel)
	}
	return join(s.path, rel)
}

func (s *snapshot) openLayer() error {
	if s.meta.Seal == "" {
		return nil
	}
	b, err := os.ReadFile(join(s.path, manifestFile))
	var l layer
	if err != nil || hash(string(b)) != s.meta.Seal || json.Unmarshal(b, &l) != nil || l.Shards == nil {
		return record.Recovery
	}
	if l.Base != "" {
		if !generation.MatchString(l.Base) || l.Base == s.meta.Op || len(l.Changed) == 0 {
			return record.Recovery
		}
		var base Meta
		if fsutil.ReadJSON(join(filepath.Dir(s.path), l.Base, "meta.json"), &base) != nil || base.Op != l.Base || base.StoreID != s.meta.StoreID || base.CounterID != s.meta.CounterID {
			return record.Recovery
		}
	}
	s.layer = &l
	return nil
}

func (s snapshot) fold(write bool) error {
	if s.layer == nil || s.layer.Base == "" {
		return nil
	}
	for key, want := range s.layer.Changed {
		rel, err := filepath.Localize(key)
		if err != nil || !filepath.IsLocal(rel) || key == "meta.json" || key == manifestFile {
			return record.Recovery
		}
		b, err := os.ReadFile(join(s.path, rel))
		if err != nil || hash(string(b)) != want {
			return i18n.Errorf("%w: invalid delta %s", record.Recovery, key)
		}
		if !write {
			continue
		}
		if err = fsutil.Write(join(filepath.Dir(s.path), s.layer.Base, rel), b); err != nil {
			return err
		}
	}
	return nil
}

func shardPath(id string) string { return join("checksums", id+".json") }
func (s snapshot) shard(id string) (map[string]string, error) {
	rows := map[string]string{}
	if s.layer == nil || s.layer.Shards[id] == "" {
		return rows, nil
	}
	b, err := os.ReadFile(s.location(shardPath(id)))
	if err != nil || hash(string(b)) != s.layer.Shards[id] || json.Unmarshal(b, &rows) != nil || rows == nil {
		return nil, record.Recovery
	}
	return rows, nil
}

func (s snapshot) exists(rel string) error {
	info, err := os.Lstat(s.location(rel))
	if err != nil || !info.Mode().IsRegular() {
		return record.Recovery
	}
	return nil
}

// Index both immutable and replaceable paths. A missing committed key is
// corruption, not a cache miss. Hash slash-separated names for portability.
func (s snapshot) read(rel string, dst any) error {
	if s.preview {
		return fmt.Errorf("preview read from output")
	}
	path := s.location(rel)
	b, err := os.ReadFile(path)
	if s.layer != nil && rel != "meta.json" {
		key := hash(filepath.ToSlash(rel))
		rows, e := s.shard(key[:3])
		if e != nil {
			return e
		}
		digest, ok := rows[key]
		if ok && (err != nil || hash(string(b)) != digest) || !ok && err == nil {
			return i18n.Errorf("%w: inconsistent %s", record.Recovery, rel)
		}
	}
	if err != nil {
		return err
	}
	return fsutil.Decode(path, b, dst)
}

func (s *snapshot) seal(old snapshot) error {
	l := &layer{Shards: map[string]string{}}
	if old.layer != nil {
		l.Base = old.layer.Base
		if l.Base == "" {
			l.Base = old.meta.Op
		}
		l.Changed = map[string]string{}
		l.Shards = maps.Clone(old.layer.Shards)
	}
	dirty := map[string]map[string]string{}
	err := filepath.WalkDir(s.path, func(path string, d os.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return record.Recovery
		}
		rel, e := filepath.Rel(s.path, path)
		if e != nil {
			return e
		}
		rel = filepath.ToSlash(rel)
		if rel == "meta.json" {
			return nil
		}
		if rel == manifestFile || strings.HasPrefix(rel, "checksums/") {
			return record.Recovery
		}
		b, e := os.ReadFile(path)
		if e != nil {
			return e
		}
		key, digest := hash(rel), hash(string(b))
		id := key[:3]
		if dirty[id] == nil {
			dirty[id], e = old.shard(id)
			if e != nil {
				return e
			}
		}
		dirty[id][key] = digest
		if l.Base != "" {
			l.Changed[rel] = digest
		}
		return nil
	})
	if err != nil {
		return err
	}
	for id, rows := range dirty {
		b, e := json.Marshal(rows)
		if e != nil {
			return e
		}
		rel := shardPath(id)
		if e = fsutil.Write(join(s.path, rel), b); e != nil {
			return e
		}
		l.Shards[id] = hash(string(b))
		if l.Base != "" {
			l.Changed[filepath.ToSlash(rel)] = l.Shards[id]
		}
	}
	b, err := json.Marshal(l)
	if err != nil {
		return err
	}
	s.meta.Seal = hash(string(b))
	s.layer = l
	return fsutil.Write(join(s.path, manifestFile), b)
}

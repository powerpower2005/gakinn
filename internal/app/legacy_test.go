package app

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/powerpower2005/gakinn/internal/config"
	"github.com/powerpower2005/gakinn/internal/fsutil"
	"github.com/powerpower2005/gakinn/internal/record"
	"github.com/powerpower2005/gakinn/internal/source"
	"github.com/powerpower2005/gakinn/internal/storage"
)

func TestComposeFromLegacyBuild(t *testing.T) {
	root := t.TempDir()
	c := &config.Config{Store: storage.Target{Type: "file", Dir: filepath.Join(root, "store")}}
	m, err := storage.Info(c.Store, false, true)
	if err != nil {
		t.Fatal(err)
	}
	// Construct the original v1 layout, before manifests and required times.
	dir := filepath.Join(c.Store.Dir, "generations", m.Op)
	key := func(v string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(v))) }
	path := filepath.Join(dir, "builds", key("api"))
	write := func(name string, v any) {
		t.Helper()
		if err := fsutil.WriteJSON(filepath.Join(path, name), v); err != nil {
			t.Fatal(err)
		}
	}
	b := record.Record{SchemaVersion: 1, Project: "api", Version: "old", Base: "1.0.0", Git: source.Git{Branch: "main", Commit: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Repository: "api"}, Artifacts: []record.Artifact{{Name: "bin", Type: "file", Platform: "linux", URI: "https://example.org/old"}}}
	write("records/"+key(b.Version)+".json", storage.Entry{Sequence: 1, Record: b})
	write("policy.json", storage.Policy{Project: "api", Strategy: "published", Last: 1})
	write("order/0.json", []storage.Summary{{Sequence: 1, Version: b.Version, Branch: "main"}})
	write("latest/"+key("main")+".json", map[string]any{"project": "api", "branch": "main", "version": "old", "sequence": 1})
	if err = fsutil.WriteJSON(filepath.Join(dir, "names", "projects.json"), []string{"api"}); err != nil {
		t.Fatal(err)
	}
	recipe := filepath.Join(root, "product.yaml")
	lock := filepath.Join(root, "product.lock.json")
	if err = os.WriteFile(recipe, []byte("product: suite\nversion: '1'\nrevision: 1\ncomponents:\n- {name: api, project: api, version: old, artifacts: [{name: bin, platform: linux}]}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	digest, err := Compose(c, recipe, lock)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = PublishProduct(c, lock, digest); err != nil {
		t.Fatal(err)
	}
	p, err := storage.GetProduct(c.Store, "suite", "1")
	if err != nil || p.PublishedAt == nil || p.CreatedAt.Equal(time.Time{}) || len(p.Components) != 1 || !p.Components[0].CreatedAt.IsZero() || p.Components[0].PublishedAt != nil {
		t.Fatal(p, err)
	}
}

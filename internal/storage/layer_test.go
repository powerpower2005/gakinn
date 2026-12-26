package storage

import (
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/powerpower2005/gakinn/internal/fsutil"
	"github.com/powerpower2005/gakinn/internal/record"
)

func activeFile(t *testing.T, target Target, counter bool, key string) string {
	t.Helper()
	var path string
	if e := (root{target, counter}).access(false, false, func(s snapshot) error { path = s.location(key); return nil }); e != nil {
		t.Fatal(e)
	}
	return path
}
func TestCorruptPublication(t *testing.T) {
	for _, fault := range []string{"body", "pointer", "page", "validLength", "revision", "shard"} {
		t.Run(fault, func(t *testing.T) {
			d := Target{Type: "file", Dir: t.TempDir(), Recovery: t.TempDir()}
			id, _, e := Context(d, "client")
			if e != nil {
				t.Fatal(e)
			}
			strategy := "revision"
			if fault == "body" {
				strategy = "published"
			}
			put := func(n uint64) error { return Publish(d, strategy, id, sample(n, id)) }
			if e = put(1); e != nil {
				t.Fatal(e)
			}
			ptr := latest("client", "main")
			old, e := os.ReadFile(activeFile(t, d, false, ptr))
			if e != nil {
				t.Fatal(e)
			}
			if e = put(3); e != nil {
				t.Fatal(e)
			}
			file := func(key string) string { return activeFile(t, d, false, key) }
			seq := uint64(2)
			switch fault {
			case "pointer":
				e = os.WriteFile(file(ptr), old, 0600)
			case "page":
				e = os.WriteFile(file(page("client", 0)), []byte("[]"), 0600)
			case "validLength":
				var rows []Summary
				path := file(page("client", 0))
				if e = fsutil.ReadJSON(path, &rows); e != nil {
					t.Fatal(e)
				}
				rows[0].Version = "ghost"
				e = fsutil.WriteJSON(path, rows)
			case "revision":
				seq = 1
				e = os.Remove(file(join(base("client"), "revisions", hash("main"), "1.json")))
			case "body":
				seq = 1
				e = os.Remove(file(body("client", "v1")))
			case "shard":
				e = os.Remove(file(shardPath(hash("builds/" + hash("client") + "/policy.json")[:3])))
			}
			if e != nil {
				t.Fatal(e)
			}
			for _, preview := range []bool{true, false} {
				d.Preview = preview
				w := sample(seq, id)
				if fault == "revision" {
					w.Version = "reused"
				}
				if fault == "body" {
					w.Base = "1.5.0"
				}
				if err := Publish(d, strategy, id, w); !errors.Is(err, record.Recovery) {
					t.Fatalf("preview=%t: %v", preview, err)
				}
			}
		})
	}
}
func TestLostMapping(t *testing.T) {
	for _, product := range []bool{false, true} {
		d := Target{Type: "local", Dir: t.TempDir(), Recovery: t.TempDir()}
		issue := func(run, digest string) error {
			if product {
				_, _, e := Reserve(d, "suite", "1", run, digest, "")
				return e
			}
			_, _, e := Allocate(d, "app", "project", "main", run, "")
			return e
		}
		for _, run := range []string{"one", "two", "three"} {
			if e := issue(run, "a"); e != nil {
				t.Fatal(e)
			}
		}
		key, run := counterKey("app", "project", "main"), "one"
		if product {
			key = pack("product", "suite")
			run = fmt.Sprintf("%x", pack("one", "1"))
		}
		if e := os.Remove(activeFile(t, d, true, join("counters", hash(key), "runs", hash(run)+".json"))); e != nil {
			t.Fatal(e)
		}
		for _, preview := range []bool{true, false} {
			d.Preview = preview
			if e := issue("one", "b"); !errors.Is(e, record.Recovery) {
				t.Fatal(product, e)
			}
		}
	}
}
func TestMissingProductIndex(t *testing.T) {
	for _, path := range []string{"revisions/1.json", "records/" + hash("one") + ".json", "order/0.json"} {
		d := Target{Type: "file", Dir: t.TempDir(), Recovery: t.TempDir()}
		m, e := Info(d, false, true)
		if e != nil {
			t.Fatal(e)
		}
		l := record.Lock{SourceID: m.StoreID, Mode: "manual", Product: record.Product{Product: "suite", Version: "one", Revision: 1, SchemaVersion: 1, CreatedAt: time.Now().UTC(), Components: []record.Component{{Name: "api", Project: "api", Base: "1.0.0", Version: "v1", Git: sample(1, m.StoreID).Git, Artifacts: []record.Artifact{{Name: "api", Type: "file", Platform: "linux", URI: "https://example.org/api"}}}}}}
		if e = l.Validate(); e != nil {
			t.Fatal(e)
		}
		if e = PutProduct(d, l); e != nil {
			t.Fatal(e)
		}
		if e = os.Remove(activeFile(t, d, false, join(prod("suite"), path))); e != nil {
			t.Fatal(e)
		}
		if path == "revisions/1.json" {
			l.Version = "two"
		} else if path == "order/0.json" {
			l.Version = "two"
			l.Revision = 2
		}
		for _, preview := range []bool{true, false} {
			d.Preview = preview
			if e = PutProduct(d, l); !errors.Is(e, record.Recovery) {
				t.Fatal(path, preview, e)
			}
		}
	}
}

func TestDeltaCrashAndBoundedWrites(t *testing.T) {
	d := Target{Type: "file", Dir: t.TempDir(), Recovery: t.TempDir()}
	id, _, e := Context(d, "client")
	if e != nil {
		t.Fatal(e)
	}
	for i := uint64(1); i <= 4; i++ {
		if e = Publish(d, "revision", id, sample(i, id)); e != nil {
			t.Fatal(e)
		}
	}
	r := root{d, false}
	// Stop after consolidating the active generation and staging a replacement.
	abort := errors.New("injected crash")
	e = r.access(true, false, func(s snapshot) error {
		if s.layer.Base == "" || len(s.layer.Changed) > 12 {
			return fmt.Errorf("unexpected delta %v", s.layer)
		}
		return r.commit(s, func(n snapshot) error {
			if err := n.write(latest("client", "main"), pointer{}); err != nil {
				return err
			}
			return abort
		})
	})
	if !errors.Is(e, abort) {
		t.Fatal(e)
	}
	if v, e := Latest(d, "client", "main"); v != "v4" || e != nil {
		t.Fatal(v, e)
	}
	if e = Publish(d, "revision", id, sample(5, id)); e != nil {
		t.Fatal(e)
	}
	rows, e := List(d, "client", "", "", 10)
	if e != nil || len(rows) != 5 {
		t.Fatal(rows, e)
	}
	for _, row := range rows {
		if _, e = Get(d, "client", row.Version); e != nil {
			t.Fatal(e)
		}
	}
	dirs, e := os.ReadDir(join(d.Dir, "generations"))
	if e != nil || len(dirs) != 2 {
		t.Fatal(dirs, e)
	}
}

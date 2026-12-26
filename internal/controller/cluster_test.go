package controller

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/powerpower2005/gakinn/internal/kube"
	"github.com/powerpower2005/gakinn/internal/record"
	"github.com/powerpower2005/gakinn/internal/source"
	"github.com/powerpower2005/gakinn/internal/storage"
)

func TestReconcile(t *testing.T)           { reconcileFixture(t, "rescan") }
func TestIndependentKinds(t *testing.T)    { reconcileFixture(t, "isolation") }
func TestRollbackAfterConfig(t *testing.T) { reconcileFixture(t, "rollback") }
func reconcileFixture(t *testing.T, scenario string) {
	remote := t.TempDir()
	if e := exec.Command("git", "init", "--bare", remote).Run(); e != nil {
		t.Fatal(e)
	}
	cfg := Config{}
	cfg.Store.Type = "git"
	cfg.Store.Remote = remote
	cfg.Sync.Interval = time.Minute
	cfg.Sync.Full = time.Hour
	cfg.Sync.History.Mode = "all"
	cfg.Sync.Projects = []string{"api"}
	target := storage.Target{Type: "git", Remote: remote}
	meta, e := storage.Info(target, false, true)
	if e != nil {
		t.Fatal(e)
	}
	w := record.Work{Record: record.Record{SchemaVersion: 1, Project: "api", Base: "1.2.0", Version: "v1", CreatedAt: time.Now().UTC(), Artifacts: []record.Artifact{{Name: "api", Platform: "linux", Type: "file", URI: "https://example.org/api"}}, Git: source.Git{Repository: "api", Commit: strings.Repeat("a", 40), Branch: "main"}}}
	if e = storage.Publish(target, "published", meta.StoreID, w); e != nil {
		t.Fatal(e)
	}
	backup := t.TempDir()
	switch scenario {
	case "rollback":
		if out, err := exec.Command("git", "clone", "--mirror", remote, backup).CombinedOutput(); err != nil {
			t.Fatalf("%s: %v", out, err)
		}
		w.Version = "v2"
		if e = storage.Publish(target, "published", meta.StoreID, w); e != nil {
			t.Fatal(e)
		}
		cfg.Sync.History.Mode = "latest"
		cfg.Sync.History.Limit = 1
	case "isolation":
		cfg.Sync.Products = []string{"suite"}
		b, err := storage.Get(target, "api", "v1")
		if err != nil {
			t.Fatal(err)
		}
		l := record.Lock{Mode: "manual", SourceID: meta.StoreID, Product: record.Product{SchemaVersion: 1, Product: "suite", Version: "product-1", Revision: 1, CreatedAt: time.Now().UTC(), Components: []record.Component{{Name: "api", Project: "api", Version: "v1", Base: b.Base, CreatedAt: b.CreatedAt, PublishedAt: b.PublishedAt, Git: b.Git, Artifacts: b.Artifacts}}}}
		if e = storage.PutProduct(target, l); e != nil {
			t.Fatal(e)
		}
	}
	def, e := kube.Bundled("buildversions")
	if e != nil {
		t.Fatal(e)
	}
	cm := kube.ConfigMap{Meta: json.RawMessage(`{"resourceVersion":"1","uid":"checkpoint"}`)}
	var mu sync.Mutex
	var existing *kube.Resource
	creates, gets := 0, 0
	srv := httptest.NewTLSServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		enc := json.NewEncoder(out)
		switch {
		case strings.Contains(r.URL.Path, "configmaps/"):
			if r.Method == "PUT" {
				var next kube.ConfigMap
				if json.NewDecoder(r.Body).Decode(&next) != nil || string(next.Meta) != string(cm.Meta) {
					out.WriteHeader(409)
					return
				}
				cm = next
			}
			enc.Encode(cm)
		case strings.Contains(r.URL.Path, "customresourcedefinitions/productversions"):
			out.WriteHeader(403)
		case strings.Contains(r.URL.Path, "customresourcedefinitions/"):
			enc.Encode(def)
		case r.Method == "GET":
			gets++
			if existing == nil || !strings.HasSuffix(r.URL.Path, existing.Meta.Name) {
				out.WriteHeader(404)
				return
			}
			enc.Encode(existing)
		case r.Method == "POST":
			var obj kube.Resource
			if json.NewDecoder(r.Body).Decode(&obj) != nil || r.URL.Query().Get("fieldValidation") != "Strict" {
				out.WriteHeader(400)
				return
			}
			if r.URL.Query().Get("dryRun") == "" {
				creates++
				existing = &obj
			}
			enc.Encode(obj)
		default:
			out.WriteHeader(405)
		}
	}))
	defer srv.Close()
	runner := Runner{Config: cfg, Cluster: &kube.Cluster{HTTP: srv.Client(), URL: srv.URL, Namespace: "payments"}, StateName: "checkpoint", Installation: "install"}
	if scenario == "isolation" {
		if err := runner.Run(); !errors.Is(err, kube.Common) {
			t.Fatal(err)
		}
		w.Version = "v2"
		if e = storage.Publish(target, "published", meta.StoreID, w); e != nil {
			t.Fatal(e)
		}
		for range 2 {
			if err := runner.Run(); !errors.Is(err, kube.Common) {
				t.Fatal(err)
			}
		}
		mu.Lock()
		defer mu.Unlock()
		if creates != 2 || existing.Meta.Name != kube.Name("build", "api", "v2") {
			t.Fatalf("healthy subscription stalled: %d creates", creates)
		}
		return
	}
	for range 2 {
		if e = runner.Run(); e != nil {
			t.Fatal(e)
		}
	}
	mu.Lock()
	if gets != 1 || creates != 1 || existing == nil {
		t.Error(fmt.Sprintf("%d GETs, %d creates", gets, creates))
	}
	existing = nil
	mu.Unlock()
	if scenario == "rollback" {
		runner.Config.Store.Remote = backup
		err := runner.Run()
		mu.Lock()
		defer mu.Unlock()
		if !errors.Is(err, record.Recovery) || creates != 1 {
			t.Fatalf("rollback accepted: creates=%d, err=%v", creates, err)
		}
		return
	}
	runner.Config.Sync.Full = time.Nanosecond
	if e = runner.Run(); e != nil {
		t.Fatal(e)
	}
	mu.Lock()
	defer mu.Unlock()
	if creates != 2 {
		t.Error("did not restore missing resource")
	}
}

package cli

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/powerpower2005/gakinn/internal/config"
	"github.com/powerpower2005/gakinn/internal/i18n"
	"github.com/powerpower2005/gakinn/internal/kubeid"
	"github.com/powerpower2005/gakinn/internal/plugin"
	"github.com/powerpower2005/gakinn/internal/record"
	"github.com/powerpower2005/gakinn/internal/source"
	"github.com/powerpower2005/gakinn/internal/storage"
	"go.yaml.in/yaml/v3"
)

// Contract checks use a fresh project namespace. They must target a test service.
func checkPlugin(c *config.Config, s plugin.Spec) error {
	if e := s.Check(); e != nil {
		return e
	}
	info, e := s.Info()
	if e != nil {
		return e
	}
	key := "test-" + strings.ToLower(rand.Text())
	switch s.Kind {
	case "counter":
		t := c.Counter
		meta, e := storage.Info(t, true, false)
		if e != nil {
			return e
		}
		if meta.CounterID == "" {
			return record.CounterMismatch
		}
		next := func(run string) (uint64, error) {
			_, n, e := storage.Allocate(t, key, "project", "main", run, meta.CounterID)
			return n, e
		}
		type result struct {
			n uint64
			e error
		}
		out := make(chan result, 2)
		for range 2 {
			go func() { n, e := next("first"); out <- result{n, e} }()
		}
		a, b := <-out, <-out
		if a.e != nil || b.e != nil || a.n != b.n || a.n == 0 {
			return i18n.Errorf("unstable allocation: %v %v", a.e, b.e)
		}
		last := a.n
		for _, run := range []string{"next", "", ""} {
			n, e := next(run)
			if e != nil {
				return e
			}
			if n <= last {
				return errors.New("counter did not increase")
			}
			last = n
		}
		if slices.Contains(info.Capabilities, "product-reservation") {
			reserve := func(d string) (uint64, error) {
				_, n, e := storage.Reserve(t, key, "v", "job", strings.Repeat(d, 64), meta.CounterID)
				return n, e
			}
			n, e := reserve("a")
			if e != nil {
				return e
			}
			if k, e := reserve("a"); e != nil || n != k {
				return errors.New("unstable product reservation")
			}
			if _, e = reserve("b"); !errors.Is(e, record.Conflict) {
				return errors.New("selection conflict not enforced")
			}
			if e = exclusive(func(i int) error {
				_, _, err := storage.Reserve(t, key, "race", "same", strings.Repeat([]string{"b", "c"}[i], 64), meta.CounterID)
				return err
			}); e != nil {
				return i18n.Errorf("product reservation: %w", e)
			}
		}
	case "store":
		t := c.Store
		id, _, e := storage.Context(t, key)
		if e != nil {
			return e
		}
		if _, e = storage.Get(t, key, "absent"); !errors.Is(e, record.NotFound) {
			return errors.New("expected missing record")
		}
		var first record.Record
		for _, n := range []uint64{2, 1, 2} {
			b := record.Record{SchemaVersion: 1, Version: fmt.Sprint(n), Project: key, Base: "1.0.0", Revision: n, CreatedAt: time.Now().UTC(), Git: source.Git{Repository: key, Branch: "main", Commit: strings.Repeat("a", 40)}, Artifacts: []record.Artifact{{Name: "file", Type: "file", Platform: "linux", URI: "https://example.org/demo"}}}
			w := record.Work{Record: b, Issuer: record.Issuer{ID: "counter-" + key, Type: "git", Scope: "project"}, Target: &id}
			if n == 2 && first.PublishedAt == nil {
				// Raw put reports already-created as conflict. The CLI wraps identical retries.
				if err := exclusive(func(i int) error {
					return s.Call("put", "build", "", map[string]any{"targetStoreId": id, "record": b, "issuer": w.Issuer, "strategy": "revision"}, nil)
				}); err != nil {
					return i18n.Errorf("concurrent create: %w", err)
				}
			}
			if e = storage.Publish(t, "revision", id, w); e != nil {
				return e
			}
			x, e := storage.Get(t, key, b.Version)
			if e != nil || x.PublishedAt == nil || !x.SameContent(b) {
				return errors.New("store round trip failed")
			}
			if n == 2 {
				if first.PublishedAt != nil && !first.PublishedAt.Equal(*x.PublishedAt) {
					return errors.New("retry changed publication time")
				}
				first = x
			}
		}
		if v, e := storage.Latest(t, key, "main"); e != nil || v != "2" {
			return errors.New("latest regressed")
		}
		rows, e := storage.List(t, key, "main", "1", 1)
		if e != nil || len(rows) != 1 || rows[0].Version != "2" {
			return errors.New("invalid publication order")
		}
		bad := first
		bad.PublishedAt = nil
		bad.Version = "foreign"
		bad.Revision = 3
		for _, test := range []struct{ id, issuer, strategy string }{{"different", "counter-" + key, "revision"}, {id, "different", "revision"}, {id, "counter-" + key, "published"}} {
			issuer := record.Issuer{ID: test.issuer, Type: "git", Scope: "project"}
			err := s.Call("put", "build", "", map[string]any{"targetStoreId": test.id, "record": bad, "issuer": issuer, "strategy": test.strategy}, nil)
			if !errors.Is(err, plugin.Conflict) {
				return i18n.Errorf("expected policy conflict, got %v", err)
			}
		}
		if _, err := storage.Get(t, key, "foreign"); !errors.Is(err, record.NotFound) {
			return errors.New("rejected write exposed")
		}
		if slices.Contains(info.Capabilities, "products") {
			l := record.Lock{Mode: "manual", SourceID: id, Product: record.Product{SchemaVersion: 1, Product: key, Version: "test", Revision: 1, CreatedAt: time.Now().UTC(), Components: []record.Component{{Name: "api", Project: key, Version: first.Version, Base: first.Base, Revision: first.Revision, Git: first.Git, Artifacts: first.Artifacts, CreatedAt: first.CreatedAt, PublishedAt: first.PublishedAt}}}}
			for range 2 {
				if e = storage.PutProduct(t, l); e != nil {
					return e
				}
			}
			product, e := storage.GetProduct(t, key, "test")
			if e != nil || !product.Same(l.Product) {
				return errors.New("product round trip failed")
			}
			dup := l
			dup.Version = "duplicate"
			if err := storage.PutProduct(t, dup); !errors.Is(err, record.Conflict) {
				return i18n.Errorf("duplicate product revision: %v", err)
			}
			if e = exclusive(func(i int) error {
				req := l
				req.Product.Product = key + "-race"
				if i == 1 {
					req.Mode = "auto"
					req.Issuer = record.Issuer{ID: "counter-" + key, Type: "git", Scope: "product"}
				}
				return storage.PutProduct(t, req)
			}); e != nil {
				return i18n.Errorf("mixed product modes: %w", e)
			}
			list, err := storage.ListProducts(t, key, "", 1)
			if err != nil || len(list) != 1 || list[0].Version != "test" {
				return errors.New("product list mismatch")
			}
		}
	case "source":
		g, id, _, e := source.Resolve(c.Source, c.PRBranch, c.RunEnv, &s, true)
		if e != nil {
			return e
		}
		again, run, _, e := source.Resolve(c.Source, c.PRBranch, c.RunEnv, &s, true)
		if e != nil {
			return e
		}
		if g != again || run != id || strings.TrimSpace(id) == "" {
			return errors.New("invalid or unstable source identity")
		}
	case "bump":
		for i, messages := range [][]string{{"fix: one", "feat: two"}, {"docs: readme"}, {"feat!: change", "fix: one"}} {
			var x struct{ Increment string }
			e = s.Call("decide", "", "", map[string]any{"base": "1.0.0", "branch": "main", "fromCommit": strings.Repeat("a", 40), "toCommit": strings.Repeat("b", 40), "messages": messages}, &x)
			if e != nil {
				return e
			}
			if want := []string{"minor", "none", "major"}[i]; x.Increment != want {
				return i18n.Errorf("bump contract case %d: expected %s, got %q", i+1, want, x.Increment)
			}
		}
	case "exporter":
		if len(info.Kinds) == 0 {
			return errors.New("no supported kinds")
		}
		for _, kind := range info.Kinds {
			if !slices.Contains(info.Schemas[kind], 1) {
				return record.Unsupported
			}
			if err := checkExport(s, kind, strings.ToLower(key)); err != nil {
				return err
			}
		}
	}
	return nil
}

func exclusive(call func(int) error) error {
	results := make(chan error, 2)
	for i := range 2 {
		go func() { results <- call(i) }()
	}
	a, b := <-results, <-results
	if a != nil {
		a, b = b, a
	}
	if a != nil || !(errors.Is(b, record.Conflict) || errors.Is(b, plugin.Conflict)) {
		return i18n.Errorf("expected one success and one conflict, got %v and %v", a, b)
	}
	return nil
}
func checkExport(s plugin.Spec, kind, key string) error {
	now := time.Now().UTC()
	probe := "version-" + strings.ToLower(rand.Text())
	b := record.Record{SchemaVersion: 1, Project: key, Version: probe, Base: "1.0.0", Revision: 1, CreatedAt: now, PublishedAt: &now, Git: source.Git{Repository: key, Branch: "main", Commit: strings.Repeat("a", 40)}, Artifacts: []record.Artifact{{Name: "a", Platform: "linux", Type: "file", URI: "https://example.org/file"}}}
	var data any = b
	if kind == "product" {
		data = record.Product{SchemaVersion: 1, Product: key, Version: probe, Revision: 1, CreatedAt: now, PublishedAt: &now, Components: []record.Component{{Name: "api", Project: key, Version: b.Version, Base: b.Base, Revision: 1, CreatedAt: now, PublishedAt: &now, Git: b.Git, Artifacts: b.Artifacts}}}
	} else if kind != "build" {
		return record.Unsupported
	}
	prior := ""
	for range 2 {
		var out struct{ Output string }
		if err := s.Call("export", kind, "", map[string]any{"kind": kind, "record": data}, &out); err != nil {
			return err
		}
		if strings.TrimSpace(out.Output) == "" || prior != "" && prior != out.Output {
			return errors.New("empty or inconsistent export")
		}
		if s.Type == "kubernetes" {
			if err := verifyKubernetesProbe(s, kind, key, probe, out.Output, data); err != nil {
				return err
			}
		} else if !strings.Contains(out.Output, key) || s.Options["mode"] != "create" && !strings.Contains(out.Output, probe) {
			return errors.New("export omitted requested identity or version")
		}
		prior = out.Output
	}
	return nil
}

func verifyKubernetesProbe(s plugin.Spec, kind, key, probe, output string, data any) error {
	resource, id := "BuildVersion", probe
	if kind == "product" {
		resource, id = "ProductVersion", "1"
	}
	name := kubeid.Name(kind, key, id)
	ns, _ := s.Options["namespace"].(string)
	if s.Options["mode"] == "create" {
		want := fmt.Sprintf("%s/%s/%s/%s", s.Options["context"], ns, resource, name)
		if strings.TrimSpace(output) != want {
			return errors.New("incorrect created resource")
		}
		return nil
	}
	var doc struct {
		API      string `yaml:"apiVersion"`
		Kind     string
		Metadata struct{ Name, Namespace string }
		Spec     map[string]any
	}
	if err := yaml.Unmarshal([]byte(output), &doc); err != nil || doc.API != "gakinn.io/v1alpha1" || doc.Kind != resource || doc.Metadata.Name != name || doc.Metadata.Namespace != ns {
		return errors.New("incorrect rendered resource")
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	var expected map[string]any
	if err = json.Unmarshal(raw, &expected); err != nil {
		return err
	}
	want, _ := json.Marshal(expected)
	got, err := json.Marshal(doc.Spec)
	if err != nil || string(want) != string(got) {
		return errors.New("exported spec differs from selected record")
	}
	return nil
}

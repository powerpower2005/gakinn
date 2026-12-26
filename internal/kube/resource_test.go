package kube

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/powerpower2005/gakinn/internal/record"
)

func TestNames(t *testing.T) {
	for _, x := range [][4]string{
		{"product", "payment", "42", "pv-payment-42"},
		{"product", "Pay/ment", "42", "pv-4f8fbb9ad93c2f78c13a18929909bea3aba7602567efa77821d209d61460"},
		{"build", "payment-service", "2.4.0-main.313.38cdcab", "bv-b0dc24e54f29bff46a7096ca033c7c762fb3be0c666ec63497fa9ed42a12"},
	} {
		if v := Name(x[0], x[1], x[2]); v != x[3] {
			t.Fatal(v)
		}
	}
}

type mock struct {
	existing    *Resource
	lose, prune bool
	writes      int
}

func (m *mock) Definition(p string) (Definition, error) { return Bundled(p) }
func (m *mock) Get(r Resource) (Resource, error) {
	if m.existing == nil {
		return Resource{}, Missing
	}
	return *m.existing, nil
}
func (m *mock) Create(r Resource, dry bool) (Resource, error) {
	if dry {
		if m.prune {
			r.Spec = json.RawMessage("{}")
		}
		return r, nil
	}
	m.writes++
	m.existing = &r
	if m.lose {
		return Resource{}, errors.New("response lost")
	}
	return r, nil
}
func TestEnsure(t *testing.T) {
	spec := `{"schemaVersion":1,"project":"client","version":"test","baseVersion":"0.1.0","git":{"repository":"client","branch":"x","commit":"1111111111111111111111111111111111111111"},"createdAt":"2026-12-21T00:00:00Z","publishedAt":"2026-12-21T00:00:01Z","artifacts":[{"name":"a","platform":"linux","type":"file","uri":"https://example.org/a","size":0,"digest":"sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}]}`
	for _, n := range []int{256, 257} {
		raw := strings.Replace(spec, `"name":"a"`, `"name":"`+strings.Repeat("가", n)+`"`, 1)
		if _, err := New("default", "build", json.RawMessage(raw)); (err == nil) != (n == 256) {
			t.Fatal(n, err)
		}
	}
	r, e := New("default", "build", json.RawMessage(spec))
	if e != nil {
		t.Fatal(e)
	}
	a, b := &mock{lose: true}, &mock{prune: true}
	for range 2 {
		if _, e = Ensure(a, r); e != nil {
			t.Fatal(e)
		}
	}
	if _, e = Ensure(b, r); e == nil || b.writes != 0 {
		t.Fatal("pruned spec should not be created")
	}
	b.prune = false
	if _, e = Ensure(b, r); e != nil || b.writes != 1 {
		t.Fatal("recovery", e)
	}
	r.Spec = json.RawMessage(strings.Replace(spec, "https://example.org/a", "https://example.org/b", 1))
	if _, e = Ensure(a, r); !errors.Is(e, record.Conflict) || a.writes != 1 {
		t.Fatal("overwrite", e)
	}
}

func TestLegacyProductComponentWithoutTimestamps(t *testing.T) {
	raw := json.RawMessage(`{"schemaVersion":1,"product":"suite","version":"1","revision":1,"createdAt":"2026-12-21T00:00:00Z","publishedAt":"2026-12-21T00:00:01Z","components":[{"name":"api","project":"client","version":"v1","baseVersion":"1.0.0","git":{"repository":"client","branch":"main","commit":"1111111111111111111111111111111111111111"},"artifacts":[{"name":"bin","platform":"linux","type":"file","uri":"https://example.org/file"}]}]}`)
	if _, e := New("default", "product", raw); e != nil {
		t.Fatal(e)
	}
}

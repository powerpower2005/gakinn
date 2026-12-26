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

func TestProductInvariants(t *testing.T) {
	counter := Target{Type: "local", Dir: t.TempDir()}
	store := Target{Type: "file", Dir: t.TempDir()}
	m, e := Info(store, false, true)
	if e != nil {
		t.Fatal(e)
	}
	a, n, e := Reserve(counter, "suite", "v1", "run", "digest", "")
	if e != nil || n != 1 {
		t.Fatal(n, e)
	}
	if _, _, e = Reserve(counter, "suite", "v1", "run", "changed", a.ID); !errors.Is(e, record.Conflict) {
		t.Fatal(e)
	}
	if _, n, e = Reserve(counter, "suite", "v2", "run", "other", a.ID); n != 2 || e != nil {
		t.Fatal(n, e)
	}
	now := time.Now().UTC()
	l := record.Lock{SourceID: m.StoreID, Mode: "auto", Issuer: a, Product: record.Product{SchemaVersion: 1, Product: "suite", CreatedAt: now, Components: []record.Component{{Name: "one", Project: "repo", Version: "x", Base: "0.1.0", CreatedAt: now, PublishedAt: &now, Git: sample(1, m.StoreID).Git, Artifacts: []record.Artifact{{Name: "a", Type: "file", Platform: "linux", URI: "https://example.org"}}}}}}
	for _, n := range []uint64{2, 1, 2} {
		l.Revision = n
		l.Version = fmt.Sprintf("v%d", n)
		if e = PutProduct(store, l); e != nil {
			t.Fatal(e)
		}
	}
	if v, e := LatestProduct(store, "suite"); e != nil || v != "v2" {
		t.Fatal(v, e)
	}
	l.Version = "new"
	if e = PutProduct(store, l); !errors.Is(e, record.Conflict) {
		t.Fatal(e)
	}
	l.Mode = "manual"
	l.Issuer = record.Issuer{}
	l.Revision = 100
	if e = PutProduct(store, l); !errors.Is(e, record.Conflict) {
		t.Fatal(e)
	}
}
func TestPendingRecovery(t *testing.T) {
	target := Target{Type: "local", Dir: t.TempDir(), Recovery: t.TempDir()}
	r := root{target, true}
	issue := func(run string) (uint64, error) {
		_, n, e := Allocate(target, "suite", "project", "main", run, "")
		return n, e
	}
	if n, e := issue("one"); n != 1 || e != nil {
		t.Fatal(n, e)
	}
	var c checkpoint
	if e := fsutil.ReadJSON(r.marker(), &c); e != nil {
		t.Fatal(e)
	}
	c.State = "pending"
	if e := fsutil.WriteJSON(r.marker(), c); e != nil {
		t.Fatal(e)
	}
	if n, e := issue("one"); n != 1 || e != nil {
		t.Fatal(n, e)
	}
	if n, e := issue("two"); n != 2 || e != nil {
		t.Fatal(n, e)
	}
	if e := fsutil.ReadJSON(r.marker(), &c); e != nil {
		t.Fatal(e)
	}
	if c.State != "confirmed" {
		t.Fatal(c)
	}
	c.State = "pending"
	c.Previous = c.Point
	c.Point = randomID()
	if e := fsutil.WriteJSON(r.marker(), c); e != nil {
		t.Fatal(e)
	}
	if _, e := issue("three"); !errors.Is(e, record.Recovery) {
		t.Fatal(e)
	}
	c.State = "confirmed"
	if e := fsutil.WriteJSON(r.marker(), c); e != nil {
		t.Fatal(e)
	}
	if _, e := issue("three"); !errors.Is(e, record.Recovery) {
		t.Fatal(e)
	}
	if e := fsutil.ReadJSON(r.marker(), &c); e != nil || c.State != "recovery-required" {
		t.Fatal(c, e)
	}
	if e := os.Remove(r.marker()); e != nil {
		t.Fatal(e)
	}
	if _, e := issue("three"); !errors.Is(e, record.Recovery) {
		t.Fatal(e)
	}
}

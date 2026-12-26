package storage

import (
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/powerpower2005/gakinn/internal/fsutil"
	"github.com/powerpower2005/gakinn/internal/record"
)

func TestFailedConfirmationKeepsGeneration(t *testing.T) {
	c := Target{Dir: t.TempDir(), Type: "local", Recovery: t.TempDir()}
	next := func(run string) (uint64, error) {
		_, n, e := Allocate(c, "app", "project", "main", run, "")
		return n, e
	}
	if n, e := next("one"); e != nil || n != 1 {
		t.Fatal(n, e)
	}
	c.checkpointWriter = func(string, checkpoint) error { return os.ErrPermission }
	if _, e := next("two"); !errors.Is(e, record.Recovery) {
		t.Fatal(e)
	}
	c.checkpointWriter = nil
	if _, e := Info(c, true, false); e != nil {
		t.Fatal(e)
	}
	var mark checkpoint
	path := root{c, true}.marker()
	if e := fsutil.ReadJSON(path, &mark); e != nil || mark.State != "pending" {
		t.Fatal(mark, e)
	}
	for _, id := range []string{mark.Point, mark.Previous} {
		if _, e := os.Stat(join(c.Dir, "generations", id, "meta.json")); e != nil {
			t.Fatal(e)
		}
	}
	c.Preview = true
	if n, e := next("two"); n != 2 || e != nil {
		t.Fatal(n, e)
	}
	if e := fsutil.ReadJSON(path, &mark); e != nil || mark.State != "pending" {
		t.Fatal(mark, e)
	}
	c.Preview = false
	if n, e := next("two"); n != 2 || e != nil {
		t.Fatal(n, e)
	}
	if e := fsutil.ReadJSON(path, &mark); e != nil || mark.State != "confirmed" {
		t.Fatal(mark, e)
	}
	if n, e := next("three"); n != 3 || e != nil {
		t.Fatal(n, e)
	}
}

func TestPartialRestoreBeforeAllocation(t *testing.T) {
	c := Target{Dir: t.TempDir(), Type: "local", Recovery: t.TempDir()}
	next := func(run string) error { _, _, e := Allocate(c, "app", "project", "main", run, ""); return e }
	for _, run := range []string{"one", "two"} {
		if e := next(run); e != nil {
			t.Fatal(e)
		}
	}
	meta, e := Info(c, true, false)
	if e != nil {
		t.Fatal(e)
	}
	p := join(c.Dir, "generations", meta.Op, "counters", hash(counterKey("app", "project", "main")), "state.json")
	var st counterState
	if e = fsutil.ReadJSON(p, &st); e != nil {
		t.Fatal(e)
	}
	st.Max = 1
	if e = fsutil.WriteJSON(p, st); e != nil {
		t.Fatal(e)
	}
	for _, preview := range []bool{true, false} {
		c.Preview = preview
		for _, run := range []string{"one", "three"} {
			if e = next(run); !errors.Is(e, record.Recovery) {
				t.Fatal(e)
			}
		}
	}
	if e = os.Remove(p); e != nil {
		t.Fatal(e)
	}
	if e = next("three"); !errors.Is(e, record.Recovery) {
		t.Fatal(e)
	}
}

func TestMissingLatestAndLegacyRead(t *testing.T) {
	d := Target{Dir: t.TempDir(), Type: "file"}
	id, _, e := Context(d, "client")
	if e != nil {
		t.Fatal(e)
	}
	if e = Publish(d, "revision", id, sample(2, id)); e != nil {
		t.Fatal(e)
	}
	m, e := Info(d, false, false)
	if e != nil {
		t.Fatal(e)
	}
	dir := join(d.Dir, "generations", m.Op)
	if e = os.Remove(join(dir, latest("client", "main"))); e != nil {
		t.Fatal(e)
	}
	if e = Publish(d, "revision", id, sample(1, id)); !errors.Is(e, record.Recovery) {
		t.Fatal(e)
	}
	if _, e = Get(d, "client", "v1"); !errors.Is(e, record.NotFound) {
		t.Fatal(e)
	}
	// Exercise actual pre-manifest v1 format separately from corruption
	// checks. A sealed generation must never accept edits to its records.
	m.Version = 1
	m.Seal = ""
	if e = fsutil.WriteJSON(join(dir, "meta.json"), m); e != nil {
		t.Fatal(e)
	}
	if e = os.Remove(join(dir, manifestFile)); e != nil {
		t.Fatal(e)
	}
	path := join(dir, body("client", "v2"))
	var old map[string]any
	if e = fsutil.ReadJSON(path, &old); e != nil {
		t.Fatal(e)
	}
	body := old["record"].(map[string]any)
	for _, key := range []string{"createdAt", "publishedAt", "schemaVersion"} {
		delete(body, key)
		if e = fsutil.WriteJSON(path, old); e != nil {
			t.Fatal(e)
		}
		r, e := Get(d, "client", "v2")
		if e != nil || r.SchemaVersion != 1 {
			t.Fatal(r, e)
		}
		if data, _ := json.Marshal(r); !json.Valid(data) || !r.CreatedAt.IsZero() {
			t.Fatal(string(data))
		}
	}
	body["schemaVersion"] = nil
	if e = fsutil.WriteJSON(path, old); e != nil {
		t.Fatal(e)
	}
	if _, e = Get(d, "client", "v2"); e == nil {
		t.Fatal("null schema version accepted")
	}
	body["schemaVersion"] = 99
	if e = fsutil.WriteJSON(path, old); e != nil {
		t.Fatal(e)
	}
	if _, e = Get(d, "client", "v2"); !errors.Is(e, record.Unsupported) {
		t.Fatal(e)
	}
}

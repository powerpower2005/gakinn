package storage

import (
	"errors"
	"os/exec"
	"sync"
	"testing"

	"github.com/powerpower2005/gakinn/internal/record"
)

func TestGitShared(t *testing.T) {
	dir := t.TempDir()
	if b, e := exec.Command("git", "init", "--bare", dir).CombinedOutput(); e != nil {
		t.Fatal(e, string(b))
	}
	target := Target{Remote: dir, Type: "git"}
	if _, _, e := Context(target, "client"); e == nil {
		t.Fatal("uninitialized store")
	}
	m, e := Info(target, false, true)
	if e != nil {
		t.Fatal(e)
	}
	m2, e := Info(target, true, true)
	if e != nil || m != m2 {
		t.Fatal(m, m2, e)
	}
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() {
			i, n, e := Allocate(target, "client", "project", "main", "run", m.CounterID)
			if e != nil || n != 1 || i.ID != m.CounterID {
				t.Errorf("allocation: %v %d", e, n)
			}
		})
	}
	wg.Wait()
	w := sample(1, m.StoreID)
	w.Type = "git"
	w.ID = m.CounterID
	if e = Publish(target, "", m.StoreID, w); e != nil {
		t.Fatal(e)
	}
	if _, e = Get(target, "client", "v1"); e != nil {
		t.Fatal(e)
	}
	if _, _, e = Allocate(target, "client", "project", "main", "run", "other"); !errors.Is(e, record.CounterMismatch) {
		t.Fatal(e)
	}
}
func TestRecovery(t *testing.T) {
	c := Target{Type: "local", Dir: t.TempDir(), Recovery: t.TempDir()}
	if _, _, e := Allocate(c, "a", "project", "", "one", ""); e != nil {
		t.Fatal(e)
	}
	if _, _, e := Allocate(c, "a", "project", "", "two", ""); e != nil {
		t.Fatal(e)
	}
	c.Recovery = ""
	if _, _, e := Allocate(c, "a", "project", "", "two", ""); !errors.Is(e, record.Recovery) {
		t.Fatal(e)
	}
}

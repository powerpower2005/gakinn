package storage

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/powerpower2005/gakinn/internal/record"
	"github.com/powerpower2005/gakinn/internal/source"
)

func TestConcurrentAllocate(t *testing.T) {
	dir := Target{Dir: t.TempDir(), Type: "local"}
	type result struct {
		run string
		rev uint64
		err error
	}
	results := make(chan result, 40)
	for i := range 40 {
		go func() {
			run := fmt.Sprint(i % 20)
			_, rev, err := Allocate(dir, "app", "project", "main", run, "")
			results <- result{run, rev, err}
		}()
	}
	seen := map[string]uint64{}
	numbers := map[uint64]bool{}
	for range 40 {
		r := <-results
		if r.err != nil {
			t.Fatal(r.err)
		}
		if x, ok := seen[r.run]; ok && x != r.rev {
			t.Fatal("unstable retry")
		}
		seen[r.run] = r.rev
		numbers[r.rev] = true
	}
	if len(seen) != 20 || len(numbers) != 20 || !numbers[20] {
		t.Fatal(seen)
	}
}

func TestBranchCounters(t *testing.T) {
	dir := Target{Dir: t.TempDir(), Type: "local"}
	for _, branch := range []string{"feature/a", "feature_a"} {
		for i := 1; i <= 2; i++ {
			_, n, err := Allocate(dir, "app", "branch", branch, "", "")
			if err != nil || n != uint64(i) {
				t.Fatal(branch, n, err)
			}
		}
	}
}

func sample(n uint64, target string) record.Work {
	return record.Work{Record: record.Record{
		SchemaVersion: 1, Project: "client", Base: "1.2.0", Version: fmt.Sprintf("v%d", n), Revision: n,
		Git:       source.Git{Branch: "main", Repository: "client", Commit: "1234567890123456789012345678901234567890"},
		CreatedAt: time.Now().UTC(), Artifacts: []record.Artifact{},
	}, Target: &target, Issuer: record.Issuer{ID: "counter-test", Scope: "project", Type: "local"}}
}

func TestOutOfOrder(t *testing.T) {
	for _, strategy := range []string{"revision", "published"} {
		t.Run(strategy, func(t *testing.T) {
			dir := Target{Dir: t.TempDir(), Type: "local"}
			id, _, err := Context(dir, "client")
			if err != nil {
				t.Fatal(err)
			}
			for _, n := range []uint64{314, 313, 314} {
				if err := Publish(dir, strategy, id, sample(n, id)); err != nil {
					t.Fatal(err)
				}
			}
			want := "v314"
			if strategy == "published" {
				want = "v313"
			}
			if v, err := Latest(dir, "client", "main"); err != nil || v != want {
				t.Fatal(v, err)
			}
			rows, err := List(dir, "client", "", "", 20)
			if err != nil || len(rows) != 2 || rows[0].Version != "v313" {
				t.Fatal(rows, err)
			}
			bad := sample(315, id)
			bad.ID = "switched"
			if err := Publish(dir, strategy, id, bad); !errors.Is(err, record.CounterMismatch) {
				t.Fatal(err)
			}
			if strategy == "revision" {
				changed := sample(314, id)
				changed.Version = "different"
				if err := Publish(dir, strategy, id, changed); !errors.Is(err, record.Conflict) {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestAbortedGeneration(t *testing.T) {
	dir := Target{Dir: t.TempDir(), Type: "local"}
	id, _, err := Context(dir, "client")
	if err != nil {
		t.Fatal(err)
	}
	if err := Publish(dir, "", id, sample(1, id)); err != nil {
		t.Fatal(err)
	}
	r := root{dir, false}
	abort := errors.New("abort")
	err = r.access(true, false, func(s snapshot) error {
		return r.commit(s, func(n snapshot) error {
			if err := n.write(latest("client", "main"), pointer{Version: "broken"}); err != nil {
				return err
			}
			return abort
		})
	})
	if !errors.Is(err, abort) {
		t.Fatal(err)
	}
	if v, err := Latest(dir, "client", "main"); err != nil || v != "v1" {
		t.Fatal(v, err)
	}
	if err := os.Rename(filepath.Join(dir.Dir, "CURRENT"), filepath.Join(dir.Dir, "saved")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Context(dir, "client"); err == nil {
		t.Fatal("missing CURRENT silently initialized")
	}
}

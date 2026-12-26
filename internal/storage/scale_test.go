package storage

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"
)

// Measure the order index separately from full record and Git transfer costs.
// Sparse fixtures also contain the two windows used for listing.
// GAKINN_FULL_SCALE also writes all records and exercises an actual new publication.
func TestOrderIndexScale(t *testing.T) {
	if os.Getenv("GAKINN_SCALE") != "1" {
		t.Skip("set GAKINN_SCALE=1 to build large index fixtures")
	}
	for _, n := range []uint64{10000, 182500, 547500} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			dir := Target{Type: "file", Dir: t.TempDir()}
			full := os.Getenv("GAKINN_FULL_SCALE") == "1"
			started := time.Now()
			r := root{dir, false}
			now := time.Now().UTC()
			err := r.access(true, true, func(s snapshot) error {
				return r.commit(s, func(next snapshot) error {
					p := Policy{Project: "client", Strategy: "published", Last: n}
					if err := next.write(join(base("client"), "policy.json"), p); err != nil {
						return err
					}
					for i := uint64(1); i <= n; i += 256 {
						var rows []Summary
						for j := i; j <= n && j < i+256; j++ {
							v := fmt.Sprintf("v%d", j)
							rows = append(rows, Summary{j, v, j, "main", now})
							if full || j > n-40 {
								b := sample(j, s.meta.StoreID).Record
								b.PublishedAt = &now
								if full {
									// No sync per fixture file. The generation is unreachable until committed.
									path := join(next.path, body("client", v))
									if j == 1 {
										if e := os.MkdirAll(filepath.Dir(path), 0700); e != nil {
											return e
										}
									}
									raw, e := json.Marshal(Entry{j, b})
									if e != nil {
										return e
									}
									if e = os.WriteFile(path, raw, 0600); e != nil {
										return e
									}
								} else if err := next.write(body("client", v), Entry{j, b}); err != nil {
									return err
								}
							}
						}
						if e := next.write(page("client", (i-1)/256), rows); e != nil {
							return e
						}
					}
					return next.write(latest("client", "main"), pointer{"client", "main", fmt.Sprintf("v%d", n), n, n})
				})
			})
			if err != nil {
				t.Fatal(err)
			}
			t.Log("fixture", time.Since(started))
			start := time.Now()
			v, e := Latest(dir, "client", "main")
			if e != nil {
				t.Fatal(e)
			}
			latestTime := time.Since(start)
			start = time.Now()
			if b, e := Get(dir, "client", v); e != nil || b.Revision != n {
				t.Fatal(e)
			}
			readTime := time.Since(start)
			start = time.Now()
			rows, e := List(dir, "client", "main", "", 20)
			if e != nil || len(rows) != 20 {
				t.Fatal(e)
			}
			first := time.Since(start)
			start = time.Now()
			rows, e = List(dir, "client", "main", rows[19].Version, 20)
			if e != nil || len(rows) != 20 || rows[0].Revision != n-20 {
				t.Fatal(e)
			}
			t.Logf("latest=%v detail=%v list=%v previous=%v", latestTime, readTime, first, time.Since(start))
			if full {
				measureFullScale(t, dir, n)
			}
		})
	}
}

func measureFullScale(t *testing.T, d Target, n uint64) {
	counter := Target{Type: "local", Dir: t.TempDir()}
	for _, op := range []string{"get", "allocate"} {
		var wg sync.WaitGroup
		durations := make([]time.Duration, 20)
		for i := range durations {
			wg.Go(func() {
				start := time.Now()
				var e error
				if op == "get" {
					_, e = Get(d, "client", fmt.Sprint("v", n-uint64(i)))
				} else {
					_, _, e = Allocate(counter, "app", "project", "main", fmt.Sprint(i), "")
				}
				durations[i] = time.Since(start)
				if e != nil {
					t.Error(e)
				}
			})
		}
		wg.Wait()
		slices.Sort(durations)
		t.Logf("%s concurrent=20 p50=%s p95=%s", op, durations[9], durations[18])
	}
	m, e := Info(d, false, false)
	if e != nil {
		t.Fatal(e)
	}
	start := time.Now()
	if e = Publish(d, "published", m.StoreID, sample(n+1, m.StoreID)); e != nil {
		t.Fatal(e)
	}
	t.Log("publish", time.Since(start))
	// Measure steady-state too, including consolidation of the previous delta.
	start = time.Now()
	if e = Publish(d, "published", m.StoreID, sample(n+2, m.StoreID)); e != nil {
		t.Fatal(e)
	}
	t.Log("publish with prior delta", time.Since(start))
	var size int64
	copyTree := func(from, to string) {
		e := filepath.WalkDir(from, func(path string, entry os.DirEntry, e error) error {
			if e != nil {
				return e
			}
			rel, e := filepath.Rel(from, path)
			if e != nil {
				return e
			}
			if entry.IsDir() {
				return os.MkdirAll(join(to, rel), 0700)
			}
			b, e := os.ReadFile(path)
			if e != nil {
				return e
			}
			size += int64(len(b))
			return os.WriteFile(join(to, rel), b, 0600)
		})
		if e != nil {
			t.Fatal(e)
		}
	}
	backup := t.TempDir()
	restore := t.TempDir()
	start = time.Now()
	copyTree(d.Dir, backup)
	t.Log("backup", time.Since(start), "bytes", size)
	start = time.Now()
	copyTree(backup, restore)
	t.Log("restore", time.Since(start))
	d.Dir = restore
	if v, e := Latest(d, "client", "main"); e != nil || v != fmt.Sprint("v", n+2) {
		t.Fatal(v, e)
	}
	if b, e := Get(d, "client", "v1"); e != nil || b.Revision != 1 {
		t.Fatal(b, e)
	}
	id, e := Info(d, false, false)
	if e != nil || id.StoreID != m.StoreID {
		t.Fatal(id, e)
	}
}

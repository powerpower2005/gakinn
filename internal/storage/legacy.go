package storage

import (
	"os"
	"strconv"

	"github.com/powerpower2005/gakinn/internal/record"
)

// V1 had no checksums. Reconcile its publication order with the original
// records and derived keys before trusting it as the first checksummed base.
func (s snapshot) checkLegacy() error {
	for _, kind := range []string{"builds", "products"} {
		dirs, err := os.ReadDir(join(s.path, kind))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		for _, d := range dirs {
			if !d.IsDir() {
				return record.Recovery
			}
			key := join(kind, d.Name(), "policy.json")
			if kind == "builds" {
				var p Policy
				if s.read(key, &p) != nil || d.Name() != hash(p.Project) || !s.legacyBuild(p) {
					return record.Recovery
				}
			} else {
				var p ProductPolicy
				if s.read(key, &p) != nil || d.Name() != hash(p.Name) || !s.legacyProduct(p) {
					return record.Recovery
				}
			}
		}
	}
	return nil
}

func (s snapshot) legacyBuild(p Policy) bool {
	if _, e := s.policy(p.Project); e != nil {
		return false
	}
	heads := map[string]pointer{}
	for seq := uint64(0); seq < p.Last; {
		var rows []Summary
		if s.read(page(p.Project, seq/256), &rows) != nil || uint64(len(rows)) != min(256, p.Last-seq) {
			return false
		}
		for _, row := range rows {
			seq++
			x, e := s.get(p.Project, row.Version)
			if e != nil || seq != row.Sequence || x.Sequence != seq || x.Record.Git.Branch != row.Branch || x.Record.Revision != row.Revision {
				return false
			}
			ref := pointer{p.Project, row.Branch, row.Version, row.Revision, seq}
			if p.Strategy == "revision" {
				var prev pointer
				if row.Revision == 0 || s.read(join(base(p.Project), "revisions", hash(row.Branch), strconv.FormatUint(row.Revision, 10)+".json"), &prev) != nil || prev != ref {
					return false
				}
			}
			if p.Strategy == "published" || heads[row.Branch].Revision < row.Revision {
				heads[row.Branch] = ref
			}
		}
	}
	for branch, want := range heads {
		var got pointer
		if s.read(latest(p.Project, branch), &got) != nil || got != want {
			return false
		}
	}
	return true
}
func (s snapshot) legacyProduct(p ProductPolicy) bool {
	if _, e := s.productPolicy(p.Name); e != nil {
		return false
	}
	var best, got productRef
	for seq := uint64(0); seq < p.Last; {
		var rows []ProductSummary
		if s.read(productPage(p.Name, seq+1), &rows) != nil || uint64(len(rows)) != min(256, p.Last-seq) {
			return false
		}
		for _, row := range rows {
			seq++
			x, e := s.product(p.Name, row.Version)
			if e != nil || row.Sequence != seq || x.Sequence != seq || x.Record.Revision != row.Revision || len(x.Record.Components) != row.Count {
				return false
			}
			ref := productRef{p.Name, row.Version, row.Revision, seq}
			var prev productRef
			if s.read(join(prod(p.Name), "revisions", strconv.FormatUint(row.Revision, 10)+".json"), &prev) != nil || prev != ref {
				return false
			}
			if best.Revision < ref.Revision {
				best = ref
			}
		}
	}
	return s.read(join(prod(p.Name), "latest.json"), &got) == nil && got == best
}

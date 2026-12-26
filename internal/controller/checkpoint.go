package controller

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"sort"

	"github.com/powerpower2005/gakinn/internal/storage"
)

var errSave = errors.New("progress was not saved")

func fingerprint(c Config) string {
	b, _ := json.Marshal(c)
	return fmt.Sprintf("%x", sha256.Sum256(b))
}
func (r Runner) checkConfig() error {
	if r.Reload == nil {
		return errors.New("cannot verify live configuration, defer cleanup")
	}
	current, e := r.Reload()
	if e != nil {
		return e
	}
	if fingerprint(current) != fingerprint(r.Config) {
		return errors.New("configuration changed, defer cleanup")
	}
	return nil
}

// Each range belongs to this subscription's saved commit. Sequence numbers
// survive fast-forwards. Never reuse them across a discontinuity or config change.
type span struct{ First, Last uint64 }

func inRanges(ranges []span, n uint64) bool {
	i := sort.Search(len(ranges), func(i int) bool { return ranges[i].Last >= n })
	return i < len(ranges) && ranges[i].First <= n
}
func (p *progress) compact(rows []storage.Row) {
	if len(p.Pending) == 0 {
		return
	}
	b, _ := json.Marshal(p.Pending)
	if len(b) < 120000 {
		return
	}
	for _, x := range rows {
		if _, ok := p.Pending[x.Version]; !ok {
			continue
		}
		if x.Sequence == 0 {
			p.Rescan = true
			continue
		}
		p.Ranges = append(p.Ranges, span{x.Sequence, x.Sequence})
	}
	clear(p.Pending)
	sort.Slice(p.Ranges, func(i, j int) bool { return p.Ranges[i].First < p.Ranges[j].First })
	merged := p.Ranges[:0]
	for _, s := range p.Ranges {
		n := len(merged)
		if n > 0 && s.First-1 <= merged[n-1].Last {
			merged[n-1].Last = max(s.Last, merged[n-1].Last)
		} else {
			merged = append(merged, s)
		}
	}
	p.Ranges = merged
	if len(merged) > 2048 {
		p.Rescan = true
		p.Ranges = nil
	}
}

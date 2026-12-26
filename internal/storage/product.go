package storage

import (
	"encoding/hex"
	"errors"
	"os"
	"slices"
	"strconv"
	"time"

	"github.com/powerpower2005/gakinn/internal/i18n"
	"github.com/powerpower2005/gakinn/internal/record"
	"github.com/powerpower2005/gakinn/internal/version"
)

type ProductPolicy struct {
	Name   string         `json:"product"`
	Mode   string         `json:"revisionMode"`
	Last   uint64         `json:"lastSequence"`
	Floor  uint64         `json:"revisionFloor,omitempty"`
	Issuer *record.Issuer `json:"issuer,omitempty"`
}
type ProductSummary struct {
	Sequence  uint64    `json:"sequence,omitempty"`
	Version   string    `json:"version"`
	Revision  uint64    `json:"revision"`
	Count     int       `json:"componentCount"`
	Published time.Time `json:"publishedAt,omitzero"`
}
type productEntry struct {
	Sequence uint64         `json:"sequence"`
	Record   record.Product `json:"record"`
}
type productRef struct {
	Name     string `json:"product"`
	Version  string `json:"version"`
	Revision uint64 `json:"revision"`
	Sequence uint64 `json:"sequence"`
}
type Name struct {
	Name string `json:"name"`
}

func prod(name string) string { return join("products", hash(name)) }
func productPage(name string, seq uint64) string {
	return join(prod(name), "order", strconv.FormatUint((seq-1)/256, 10)+".json")
}
func productBody(name, v string) string { return join(prod(name), "records", hash(v)+".json") }
func (s snapshot) productPolicy(name string) (ProductPolicy, error) {
	var p ProductPolicy
	e := s.read(join(prod(name), "policy.json"), &p)
	if os.IsNotExist(e) {
		if _, err := os.Stat(s.location(prod(name))); os.IsNotExist(err) {
			return ProductPolicy{Name: name}, nil
		}
	}
	if e != nil {
		return p, e
	}
	if p.Name != name || p.Last == 0 || p.Mode != "auto" && p.Mode != "manual" || (p.Mode == "auto") != (p.Issuer != nil) {
		return p, errors.New("invalid product policy")
	}
	return p, nil
}
func (p ProductPolicy) Check(mode string, i record.Issuer) error {
	if mode != "manual" && mode != "auto" || p.Mode != "" && p.Mode != mode {
		return i18n.Errorf("%w: incompatible product revision mode", record.Conflict)
	}
	if mode == "auto" && (i.ID == "" || i.Type == "" || i.Scope != "product" || p.Issuer != nil && *p.Issuer != i) || mode == "manual" && i != (record.Issuer{}) {
		return record.CounterMismatch
	}
	return nil
}
func Reserve(t Target, name, version, run, digest, expected string) (record.Issuer, uint64, error) {
	if run == "" || t.Type == "" {
		return record.Issuer{}, 0, errors.New("auto product revision requires counter and execution ID (run-id-env)")
	}
	return allocate(t, pack("product", name), "product", hex.EncodeToString([]byte(pack(run, version))), expected, digest)
}
func (s snapshot) product(name, v string) (productEntry, error) {
	var x productEntry
	x.Record.SchemaVersion = 1
	err := s.read(productBody(name, v), &x)
	if os.IsNotExist(err) {
		return x, record.NotFound
	}
	if err != nil {
		return x, err
	}
	if x.Sequence == 0 || x.Record.Product != name || x.Record.Version != v {
		return x, errors.New("invalid stored product")
	}
	return x, x.Record.ValidateStored()
}

// Read the policy and every selected build in a single immutable snapshot.
func ProductInputs(t Target, name string, keys [][2]string) (string, ProductPolicy, []record.Record, error) {
	var id string
	var policy ProductPolicy
	var builds []record.Record
	if t.External != nil {
		return externalInputs(t, name, keys)
	}
	err := (root{t, false}).access(false, false, func(s snapshot) error {
		id = s.meta.StoreID
		var e error
		policy, e = s.productPolicy(name)
		if e != nil {
			return e
		}
		for _, k := range keys {
			x, e := s.get(k[0], k[1])
			if e != nil {
				return i18n.Errorf("%s %s: %w", k[0], k[1], e)
			}
			builds = append(builds, x.Record)
		}
		return nil
	})
	return id, policy, builds, err
}
func PutProduct(t Target, l record.Lock) error {
	if t.External != nil {
		return externalPutProduct(t, l)
	}
	r := root{t, false}
	return r.access(true, false, func(s snapshot) error {
		if l.SourceID != s.meta.StoreID {
			return record.StoreMismatch
		}
		name := l.Product.Product
		p, e := s.productPolicy(name)
		if e != nil {
			return e
		}
		if e = p.Check(l.Mode, l.Issuer); e != nil {
			return e
		}
		if prior, err := s.product(name, l.Version); err == nil {
			if prior.Record.Same(l.Product) {
				if t.Preview && t.Plan != nil {
					var x productRef
					if s.read(join(prod(name), "latest.json"), &x) != nil || x.Name != name || x.Version == "" {
						return record.Recovery
					}
					*t.Plan = Plan{"duplicate", x.Version, l.Mode}
				}
				return nil
			}
			return prior.Record.ConflictWith(l.Product)
		} else if !errors.Is(err, record.NotFound) {
			return err
		}
		if l.Revision <= p.Floor {
			return record.Conflict
		}
		rev := join(prod(name), "revisions", strconv.FormatUint(l.Revision, 10)+".json")
		var previous productRef
		if e = s.read(rev, &previous); e == nil {
			return i18n.Errorf("%w: product revision already published", record.Conflict)
		} else if !os.IsNotExist(e) {
			return e
		}
		var prev productRef
		last := join(prod(name), "latest.json")
		if p.Last > 0 {
			if e = s.read(last, &prev); e != nil {
				return e
			}
			if prev.Name != name || prev.Revision == 0 || prev.Sequence > p.Last {
				return errors.New("invalid product latest pointer")
			}
		}
		if t.Preview && t.Plan != nil {
			candidate := prev.Version
			if prev.Revision < l.Revision {
				candidate = l.Version
			}
			*t.Plan = Plan{"new", candidate, l.Mode}
		}
		p.Last++
		if p.Last == 0 {
			return errors.New("sequence overflow")
		}
		p.Mode = l.Mode
		if l.Mode == "auto" {
			p.Issuer = &l.Issuer
		}
		now := time.Now().UTC()
		l.PublishedAt = &now
		ref := productRef{name, l.Version, l.Revision, p.Last}
		return r.commit(s, func(n snapshot) error {
			if e := n.write(productBody(name, l.Version), productEntry{p.Last, l.Product}); e != nil {
				return e
			}
			if e := n.write(join(prod(name), "policy.json"), p); e != nil {
				return e
			}
			if e := n.write(rev, ref); e != nil {
				return e
			}
			if prev.Revision < l.Revision {
				if e := n.write(last, ref); e != nil {
					return e
				}
			}
			if p.Last == 1 {
				var names []string
				if e := s.read("names/products.json", &names); e != nil && !os.IsNotExist(e) {
					return e
				}
				names = append(names, name)
				slices.Sort(names)
				if e := n.write("names/products.json", names); e != nil {
					return e
				}
			}
			path := productPage(name, p.Last)
			var rows []ProductSummary
			if (p.Last-1)%256 != 0 {
				if e := s.read(path, &rows); e != nil {
					return e
				}
			}
			if uint64(len(rows)) != (p.Last-1)%256 {
				return errors.New("product order inconsistent")
			}
			return n.write(path, append(rows, ProductSummary{p.Last, l.Version, l.Revision, len(l.Components), now}))
		})
	})
}
func GetProduct(t Target, name, v string) (record.Product, error) {
	var x productEntry
	x.Record.SchemaVersion = 1
	if t.External != nil {
		err := t.call("get-product", params{"product": name, "version": v}, &x.Record)
		if err != nil {
			return x.Record, err
		}
		if x.Record.Product != name || x.Record.Version != v {
			return x.Record, record.Storage
		}
		return x.Record, x.Record.ValidateStored()
	}
	e := (root{t, false}).access(false, false, func(s snapshot) error { var err error; x, err = s.product(name, v); return err })
	return x.Record, e
}
func LatestProduct(t Target, name string) (string, error) {
	var p productRef
	if t.External != nil {
		e := t.call("latest-product", params{"product": name}, &p)
		if e == nil && (!version.Valid(p.Version) || p.Name != "" && p.Name != name) {
			return "", record.Storage
		}
		return p.Version, e
	}
	e := (root{t, false}).access(false, false, func(s snapshot) error {
		e := s.read(join(prod(name), "latest.json"), &p)
		if os.IsNotExist(e) {
			return record.NotFound
		}
		if e == nil && (p.Name != name || p.Version == "" || p.Revision == 0) {
			return errors.New("invalid latest product")
		}
		if e == nil {
			if _, err := s.product(name, p.Version); err != nil {
				return record.Recovery
			}
		}
		return e
	})
	return p.Version, e
}
func ListProducts(t Target, name, before string, limit int) ([]ProductSummary, error) {
	rows := []ProductSummary{}
	if t.External != nil {
		e := t.call("list-products", params{"product": name, "before": before, "limit": limit}, &rows)
		if e == nil {
			seen := map[string]bool{before: true}
			nums := map[uint64]bool{}
			if limit > 0 && len(rows) > limit {
				return nil, record.Storage
			}
			for _, x := range rows {
				if !version.Valid(x.Version) || x.Count < 1 || x.Revision == 0 || seen[x.Version] || nums[x.Revision] || x.Sequence != 0 {
					return nil, record.Storage
				}
				seen[x.Version] = true
				nums[x.Revision] = true
			}
		}
		return rows, e
	}
	e := (root{t, false}).access(false, false, func(s snapshot) error {
		p, e := s.productPolicy(name)
		if e != nil {
			return e
		}
		seq := p.Last
		if before != "" {
			x, e := s.product(name, before)
			if e != nil {
				return e
			}
			seq = x.Sequence - 1
		}
		for seq > 0 && len(rows) < limit {
			var page []ProductSummary
			if e = s.read(productPage(name, seq), &page); e != nil {
				return e
			}
			for i := int((seq - 1) % 256); i >= 0 && len(rows) < limit; i-- {
				if i >= len(page) || page[i].Sequence != seq {
					return errors.New("invalid product order")
				}
				if err := s.exists(productBody(name, page[i].Version)); err != nil {
					return err
				}
				page[i].Sequence = 0
				rows = append(rows, page[i])
				seq--
			}
		}
		return nil
	})
	return rows, e
}
func Names(t Target, kind, after string, limit int) ([]Name, error) {
	rows := []Name{}
	if kind != "projects" && kind != "products" {
		return nil, errors.New("invalid kind")
	}
	if t.External != nil {
		e := t.call(kind, params{"after": after, "limit": limit}, &rows)
		if e == nil {
			if limit > 0 && len(rows) > limit {
				return nil, record.Storage
			}
			for _, row := range rows {
				if !version.Name.MatchString(row.Name) || row.Name <= after {
					return nil, record.Storage
				}
				after = row.Name
			}
		}
		return rows, e
	}
	e := (root{t, false}).access(false, false, func(s snapshot) error {
		var names []string
		e := s.read(join("names", kind+".json"), &names)
		if os.IsNotExist(e) {
			return nil
		}
		if e != nil {
			return e
		}
		for _, n := range names {
			if n > after {
				rows = append(rows, Name{n})
				if len(rows) == limit {
					break
				}
			}
		}
		return nil
	})
	return rows, e
}

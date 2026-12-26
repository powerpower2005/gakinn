package storage

import (
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/powerpower2005/gakinn/internal/i18n"
	"github.com/powerpower2005/gakinn/internal/plugin"
	"github.com/powerpower2005/gakinn/internal/record"
)

// ExternalInfo obtains the protocol's storage format without a write.
func ExternalInfo(t Target, project string) (Meta, error) {
	meta := Meta{Version: 1}
	if t.External == nil {
		return Meta{}, record.Unsupported
	}
	if err := t.call("build-context", params{"project": project}, &meta); err != nil {
		return Meta{}, err
	}
	if strings.TrimSpace(meta.StoreID) == "" {
		return Meta{}, record.StoreMismatch
	}
	if meta.Version <= 0 {
		return Meta{}, record.Unsupported
	}
	return meta, nil
}

func validIssuer(i record.Issuer, product bool) bool {
	return strings.TrimSpace(i.ID) != "" && strings.TrimSpace(i.Type) != "" && (product && i.Scope == "product" || !product && (i.Scope == "project" || i.Scope == "branch"))
}

type params map[string]any

func (t Target) call(op string, input params, out any) error {
	schema, cap := "", ""
	if t.External.Kind == "store" {
		schema = "build"
		if strings.Contains(op, "product") {
			schema = "product"
			cap = "products"
		}
		if op == "projects" {
			cap = "projects"
		}
		if op == "products" {
			cap = "products-list"
		}
	} else if op == "reserve-product" {
		cap = "product-reservation"
	}
	if t.Preview && (strings.HasPrefix(op, "put") || op == "increase" || op == "reserve-product") {
		return fmt.Errorf("write in dry run")
	}
	e := t.External.Call(op, schema, cap, input, out)
	if errors.Is(e, plugin.Conflict) {
		return record.Conflict
	}
	if errors.Is(e, plugin.Missing) {
		return record.NotFound
	}
	if e != nil {
		return i18n.Errorf("%w: %w", record.Storage, e)
	}
	return nil
}
func externalAllocate(t Target, key, scope, run, expected, digest string) (record.Issuer, uint64, error) {
	var v struct {
		CounterID string
		Count     uint64
	}
	op := "increase"
	m := params{"key": hex.EncodeToString([]byte(key)), "run": run, "expectedCounterId": expected}
	if digest != "" {
		op = "reserve-product"
		m["selectionDigest"] = digest
	}
	if t.Preview {
		if digest != "" {
			i, e := t.External.Info()
			if e != nil {
				return record.Issuer{}, 0, e
			}
			if !slices.Contains(i.Capabilities, "product-reservation") {
				return record.Issuer{}, 0, record.Unsupported
			}
		}
		op = "id"
		m = params{}
	}
	err := t.call(op, m, &v)
	if err == nil && (v.CounterID == "" || !t.Preview && v.Count == 0 || expected != "" && expected != v.CounterID) {
		err = record.CounterMismatch
	}
	return record.Issuer{ID: v.CounterID, Type: t.Type, Scope: scope}, v.Count, err
}
func externalPublish(t Target, strategy, id string, w record.Work) error {
	actual, p, e := Context(t, w.Project)
	if e != nil {
		return e
	}
	if id != actual || w.Target != nil && *w.Target != id {
		return record.StoreMismatch
	}
	if e = p.Check(strategy, w.Revision != 0, w.Issuer); e != nil {
		return e
	}
	m := params{"targetStoreId": id, "record": w.Record}
	if strategy != "" {
		m["strategy"] = strategy
	}
	if w.Revision != 0 {
		m["issuer"] = w.Issuer
	}
	if !t.Preview {
		e = t.call("put", m, nil)
		if !errors.Is(e, record.Conflict) {
			return e
		}
	}
	prior, e := Get(t, w.Project, w.Version)
	if t.Preview && t.Plan != nil && (e == nil || errors.Is(e, record.NotFound)) {
		status := "new"
		if e == nil {
			status = "duplicate"
		}
		latest, err := Latest(t, w.Project, w.Git.Branch)
		if err != nil && !errors.Is(err, record.NotFound) {
			return err
		}
		if p.Strategy != "" {
			strategy = p.Strategy
		}
		if strategy == "" {
			strategy = "published"
			if w.Revision > 0 {
				strategy = "revision"
			}
		}
		if status == "new" {
			if latest == "" || strategy == "published" {
				latest = w.Version
			} else {
				current, err := Get(t, w.Project, latest)
				if err != nil {
					return err
				}
				if current.Revision == w.Revision {
					return record.Conflict
				}
				if current.Revision < w.Revision {
					latest = w.Version
				}
			}
		}
		*t.Plan = Plan{status, latest, strategy}
	}
	if errors.Is(e, record.NotFound) {
		if t.Preview {
			return nil
		}
		return record.Conflict
	}
	if e != nil {
		return e
	}
	if !prior.SameContent(w.Record) {
		return prior.ConflictWith(w.Record)
	}
	actual, p, e = Context(t, w.Project)
	if e != nil {
		return e
	}
	if id != actual {
		return record.StoreMismatch
	}
	return p.Check(strategy, w.Revision != 0, w.Issuer)
}
func externalInputs(t Target, name string, keys [][2]string) (string, ProductPolicy, []record.Record, error) {
	var v struct {
		StoreID      string
		RevisionMode string
		Issuer       *record.Issuer
	}
	e := t.call("product-context", params{"product": name}, &v)
	p := ProductPolicy{Name: name, Mode: v.RevisionMode, Issuer: v.Issuer}
	if e != nil {
		return "", p, nil, e
	}
	if v.RevisionMode != "" && v.RevisionMode != "manual" && v.RevisionMode != "auto" || (v.RevisionMode == "auto") != (v.Issuer != nil) || v.Issuer != nil && !validIssuer(*v.Issuer, true) {
		return "", p, nil, record.Storage
	}
	if v.StoreID == "" {
		return "", p, nil, record.StoreMismatch
	}
	var builds []record.Record
	for _, k := range keys {
		b, e := Get(t, k[0], k[1])
		if e != nil {
			return "", p, nil, e
		}
		id, _, e := Context(t, k[0])
		if e != nil {
			return "", p, nil, e
		}
		if id != v.StoreID {
			return "", p, nil, record.StoreMismatch
		}
		builds = append(builds, b)
	}
	return v.StoreID, p, builds, nil
}
func externalPutProduct(t Target, l record.Lock) error {
	check := func() error {
		id, p, _, e := externalInputs(t, l.Product.Product, nil)
		if e != nil {
			return e
		}
		if id != l.SourceID {
			return record.StoreMismatch
		}
		return p.Check(l.Mode, l.Issuer)
	}
	if e := check(); e != nil {
		return e
	}
	m := params{"record": l.Product, "revisionMode": l.Mode, "sourceStoreId": l.SourceID}
	if l.Mode == "auto" {
		m["issuer"] = l.Issuer
	}
	if !t.Preview {
		if e := t.call("put-product", m, nil); !errors.Is(e, record.Conflict) {
			return e
		}
	}
	prior, e := GetProduct(t, l.Product.Product, l.Version)
	if t.Preview && t.Plan != nil && (e == nil || errors.Is(e, record.NotFound)) {
		status := "new"
		if e == nil {
			status = "duplicate"
		}
		latest, err := LatestProduct(t, l.Product.Product)
		if err != nil && !errors.Is(err, record.NotFound) {
			return err
		}
		if status == "new" {
			if latest == "" {
				latest = l.Version
			} else {
				current, err := GetProduct(t, l.Product.Product, latest)
				if err != nil {
					return err
				}
				if current.Revision == l.Revision {
					return record.Conflict
				}
				if current.Revision < l.Revision {
					latest = l.Version
				}
			}
		}
		*t.Plan = Plan{status, latest, l.Mode}
	}
	if errors.Is(e, record.NotFound) {
		if t.Preview {
			return nil
		}
		return record.Conflict
	}
	if e != nil {
		return e
	}
	if !prior.Same(l.Product) {
		return prior.ConflictWith(l.Product)
	}
	return check()
}

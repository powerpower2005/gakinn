// Package kube is shared only by the two optional Kubernetes binaries.
package kube

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/powerpower2005/gakinn/crds"
	"github.com/powerpower2005/gakinn/internal/fsutil"
	"github.com/powerpower2005/gakinn/internal/i18n"
	"github.com/powerpower2005/gakinn/internal/kubeid"
	"github.com/powerpower2005/gakinn/internal/record"
	"go.yaml.in/yaml/v3"
)

const API = "gakinn.io/v1alpha1"

var dns = regexp.MustCompile("^[a-z0-9]([a-z0-9-]*[a-z0-9])?$")
var Missing = errors.New("Kubernetes resource not found")
var Common = errors.New("cluster access failure")

type Metadata struct {
	Name            string            `json:"name"`
	Namespace       string            `json:"namespace"`
	Annotations     map[string]string `json:"annotations,omitempty"`
	UID             string            `json:"uid,omitempty"`
	ResourceVersion string            `json:"resourceVersion,omitempty"`
}
type Resource struct {
	API  string          `json:"apiVersion"`
	Kind string          `json:"kind"`
	Meta Metadata        `json:"metadata"`
	Spec json.RawMessage `json:"spec"`
}

func Name(kind, name, id string) string { return kubeid.Name(kind, name, id) }
func New(ns, kind string, data json.RawMessage) (Resource, error) {
	r := Resource{API: API, Meta: Metadata{Namespace: ns}, Spec: data}
	if !dns.MatchString(ns) || len(ns) > 63 {
		return r, errors.New("invalid namespace")
	}
	switch kind {
	case "product":
		var p record.Product
		if e := fsutil.Decode("product", data, &p); e != nil {
			return r, e
		}
		if e := p.Validate(); e != nil {
			return r, e
		}
		if p.PublishedAt == nil {
			return r, errors.New("unpublished product")
		}
		r.Kind = "ProductVersion"
		r.Meta.Name = Name(kind, p.Product, strconv.FormatUint(p.Revision, 10))
	case "build":
		var b record.Record
		if e := fsutil.Decode("build", data, &b); e != nil {
			return r, e
		}
		if e := b.Validate(); e != nil {
			return r, e
		}
		if b.PublishedAt == nil {
			return r, errors.New("unpublished build")
		}
		r.Kind = "BuildVersion"
		r.Meta.Name = Name(kind, b.Project, b.Version)
	default:
		return r, record.Unsupported
	}
	d, e := Bundled(r.Plural())
	if e != nil {
		return r, e
	}
	return r, d.Check(r)
}

var schemaCache sync.Map

func Bundled(p string) (Definition, error) {
	if d, ok := schemaCache.Load(p); ok {
		return d.(Definition), nil
	}
	var doc map[string]any
	var d Definition
	data, e := crds.Files.ReadFile(p + ".yaml")
	if e != nil {
		return d, e
	}
	if e = yaml.Unmarshal(data, &doc); e != nil {
		return d, e
	}
	b, e := json.Marshal(doc)
	if e != nil {
		return d, e
	}
	e = json.Unmarshal(b, &d)
	if e == nil {
		schemaCache.Store(p, d)
	}
	return d, e
}
func (r Resource) Plural() string { return strings.ToLower(r.Kind) + "s" }
func value(data []byte) any {
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	var v any
	if d.Decode(&v) != nil {
		return nil
	}
	return v
}
func (r Resource) Equal(b Resource) bool {
	return r.Meta.Name == b.Meta.Name && r.Meta.Namespace == b.Meta.Namespace && r.Kind == b.Kind && r.API == b.API && reflect.DeepEqual(value(r.Spec), value(b.Spec))
}

type Schema struct {
	Required                                 []string
	Enum                                     []json.RawMessage
	MinItems, MaxItems, MinLength, MaxLength *int
	Minimum, Maximum                         *uint64
	Pattern, Format                          string
	Type                                     string            `json:"type"`
	Props                                    map[string]Schema `json:"properties"`
	Items                                    *Schema           `json:"items"`
}

func (s Schema) Check(x any) error {
	if len(s.Enum) > 0 {
		raw, e := json.Marshal(x)
		if e != nil {
			return e
		}
		matched := false
		for _, a := range s.Enum {
			if bytes.Equal(a, raw) {
				matched = true
				break
			}
		}
		if !matched {
			return record.Unsupported
		}
	}
	switch v := x.(type) {
	case map[string]any:
		if s.Type != "object" {
			return record.Unsupported
		}
		for _, k := range s.Required {
			if _, ok := v[k]; !ok {
				return i18n.Errorf("%s required: %w", k, record.Unsupported)
			}
		}
		for k, b := range v {
			if e := s.Props[k].Check(b); e != nil {
				return i18n.Errorf("%s: %w", k, e)
			}
		}
	case []any:
		if s.Type != "array" || s.Items == nil || !bounded(len(v), s.MinItems, s.MaxItems) {
			return record.Unsupported
		}
		for _, b := range v {
			if e := s.Items.Check(b); e != nil {
				return e
			}
		}
	case string:
		if s.Format == "date-time" {
			if _, e := time.Parse(time.RFC3339Nano, v); e != nil {
				return record.Unsupported
			}
		}
		if s.Pattern != "" {
			if ok, e := regexp.MatchString(s.Pattern, v); e != nil || !ok {
				return record.Unsupported
			}
		}
		if s.Type != "string" || !bounded(utf8.RuneCountInString(v), s.MinLength, s.MaxLength) {
			return record.Unsupported
		}
	case json.Number:
		n, e := strconv.ParseUint(v.String(), 10, 64)
		if s.Type != "integer" || e != nil || s.Minimum != nil && n < *s.Minimum || s.Maximum != nil && n > *s.Maximum {
			return record.Unsupported
		}
	default:
		return record.Unsupported
	}
	return nil
}

func bounded(n int, lo, hi *int) bool { return (lo == nil || n >= *lo) && (hi == nil || n <= *hi) }

type Definition struct {
	Spec struct {
		Versions []struct {
			Name   string
			Served bool
			Schema struct{ OpenAPIV3Schema Schema }
		}
	}
}

func (d Definition) Check(r Resource) error {
	for _, v := range d.Spec.Versions {
		if v.Name == "v1alpha1" && v.Served {
			return v.Schema.OpenAPIV3Schema.Props["spec"].Check(value(r.Spec))
		}
	}
	return i18n.Errorf("%w: CRD must serve %s", record.Unsupported, API)
}

type Client interface {
	Definition(plural string) (Definition, error)
	Get(r Resource) (Resource, error)
	Create(r Resource, dry bool) (Resource, error)
}

func Ensure(c Client, r Resource) (bool, error) {
	d, e := c.Definition(r.Plural())
	if e != nil {
		return false, i18n.Errorf("%w: CRD %s: %w", Common, r.Plural(), e)
	}
	if e = d.Check(r); e != nil {
		return false, i18n.Errorf("%w: incompatible CRD: %w", Common, e)
	}
	prior, e := c.Get(r)
	if e == nil {
		if !r.Equal(prior) {
			return false, record.Conflict
		}
		return false, nil
	}
	if !errors.Is(e, Missing) {
		return false, e
	}
	preview, e := c.Create(r, true)
	if e == nil && !r.Equal(preview) {
		return false, i18n.Errorf("%w: server dry-run changed spec", record.Unsupported)
	}
	if e == nil {
		created, err := c.Create(r, false)
		if err == nil {
			if !r.Equal(created) {
				return false, record.Conflict
			}
			return true, nil
		}
		e = err
	}
	actual, err := c.Get(r)
	if err != nil {
		return false, e
	}
	if !r.Equal(actual) {
		return false, record.Conflict
	}
	return false, nil
}

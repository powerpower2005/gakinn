package record

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/powerpower2005/gakinn/internal/i18n"
	"github.com/powerpower2005/gakinn/internal/source"
	"github.com/powerpower2005/gakinn/internal/version"
)

type Component struct {
	Name        string     `json:"name"`
	Project     string     `json:"project"`
	Version     string     `json:"version"`
	Base        string     `json:"baseVersion"`
	Revision    uint64     `json:"revision,omitempty"`
	Git         source.Git `json:"git"`
	CreatedAt   time.Time  `json:"createdAt,omitzero"`
	PublishedAt *time.Time `json:"publishedAt,omitempty"`
	CI          *source.CI `json:"ci,omitempty"`
	Artifacts   []Artifact `json:"artifacts"`
}
type Product struct {
	SchemaVersion int         `json:"schemaVersion"`
	Product       string      `json:"product"`
	Version       string      `json:"version"`
	Revision      uint64      `json:"revision"`
	CreatedAt     time.Time   `json:"createdAt,omitzero"`
	PublishedAt   *time.Time  `json:"publishedAt,omitempty"`
	Components    []Component `json:"components"`
}
type Lock struct {
	Product
	Issuer
	SourceID string `json:"sourceStoreId"`
	Mode     string `json:"revisionMode"`
}

func (p *Product) Sort() {
	slices.SortFunc(p.Components, func(a, b Component) int { return strings.Compare(a.Name, b.Name) })
	for _, c := range p.Components {
		slices.SortFunc(c.Artifacts, func(a, b Artifact) int {
			if a.Name != b.Name {
				return strings.Compare(a.Name, b.Name)
			}
			return strings.Compare(a.Platform, b.Platform)
		})
	}
}
func (p Product) Validate() error       { return p.validate(false) }
func (p Product) ValidateStored() error { return p.validate(true) }
func (p Product) validate(legacy bool) error {
	if p.SchemaVersion != 1 {
		return Unsupported
	}
	if !version.Name.MatchString(p.Product) || !version.Valid(p.Version) || (!legacy && p.CreatedAt.IsZero()) || p.Revision == 0 || len(p.Components) == 0 {
		return fmt.Errorf("invalid product record")
	}
	names := map[string]bool{}
	for _, c := range p.Components {
		if !version.Name.MatchString(c.Name) || names[c.Name] || len(c.Artifacts) == 0 || c.PublishedAt != nil && c.PublishedAt.IsZero() {
			return i18n.Errorf("invalid or duplicate component %s", c.Name)
		}
		names[c.Name] = true
		b := Record{SchemaVersion: 1, Project: c.Project, Version: c.Version, Base: c.Base, Revision: c.Revision, Git: c.Git, Artifacts: c.Artifacts, CreatedAt: c.CreatedAt, CI: c.CI}
		// Component provenance is copied verbatim, including missing legacy times.
		if err := b.ValidateStored(); err != nil {
			return i18n.Errorf("%s: %w", c.Name, err)
		}
		for _, a := range c.Artifacts {
			if a.Image() {
				repo, d, ok := strings.Cut(a.URI, "@")
				if !ok || !strings.Contains(repo, "/") || !digestRE.MatchString(d) {
					return i18n.Errorf("%s: require pinned image URI for %s", c.Name, a.Name)
				}
			}
		}
	}
	return nil
}
func (a Artifact) Image() bool { return a.Type == "oci" || a.Type == "image" || a.Type == "docker" }
func (l Lock) Selection() string {
	h := sha256.New()
	number := func(n int) { h.Write(binary.BigEndian.AppendUint32(nil, uint32(n))) }
	fields := func(v ...string) {
		for _, s := range v {
			number(len(s))
			h.Write([]byte(s))
		}
	}
	fields("gakinn-selection-v1", l.SourceID, l.Product.Product, l.Version)
	number(len(l.Components))
	for _, c := range l.Components {
		fields(c.Name, c.Project, c.Version)
		number(len(c.Artifacts))
		for _, a := range c.Artifacts {
			fields(a.Name, a.Platform, a.Type, a.URI)
		}
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}
func (p Product) Same(o Product) bool {
	p.Sort()
	o.Sort()
	return p.Product == o.Product && p.Version == o.Version && p.Revision == o.Revision && reflect.DeepEqual(p.Components, o.Components)
}

type Change struct {
	Name   string     `json:"name"`
	Status string     `json:"status"`
	Before *Component `json:"before"`
	After  *Component `json:"after"`
	Fields []string   `json:"fields"`
}

func Diff(a, b Product) []Change {
	a.Sort()
	b.Sort()
	m := map[string]*Change{}
	for i, c := range a.Components {
		m[c.Name] = &Change{Name: c.Name, Before: &a.Components[i], Fields: []string{}}
	}
	for i, c := range b.Components {
		if m[c.Name] == nil {
			m[c.Name] = &Change{Name: c.Name, Fields: []string{}}
		}
		m[c.Name].After = &b.Components[i]
	}
	out := []Change{}
	for _, row := range m {
		x, y := row.Before, row.After
		switch {
		case x == nil:
			row.Status = "added"
		case y == nil:
			row.Status = "removed"
		default:
			row.Status = "unchanged"
			compare := func(k string, a, b any) {
				if !reflect.DeepEqual(a, b) {
					row.Status = "changed"
					row.Fields = append(row.Fields, k)
				}
			}
			compare("project", x.Project, y.Project)
			compare("version", x.Version, y.Version)
			compare("revision", x.Revision, y.Revision)
			compare("git", x.Git, y.Git)
			if len(x.Artifacts) != len(y.Artifacts) {
				compare("artifacts", len(x.Artifacts), len(y.Artifacts))
			} else {
				for i, l := range x.Artifacts {
					r := y.Artifacts[i]
					prefix := fmt.Sprintf("artifacts[%d].", i)
					compare(prefix+"name", l.Name, r.Name)
					compare(prefix+"platform", l.Platform, r.Platform)
					compare(prefix+"type", l.Type, r.Type)
					compare(prefix+"uri", l.URI, r.URI)
					compare(prefix+"digest", l.Digest, r.Digest)
					compare(prefix+"size", l.Size, r.Size)
				}
			}
		}
		out = append(out, *row)
	}
	slices.SortFunc(out, func(a, b Change) int { return strings.Compare(a.Name, b.Name) })
	return out
}

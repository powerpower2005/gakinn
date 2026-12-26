package app

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/powerpower2005/gakinn/internal/config"
	"github.com/powerpower2005/gakinn/internal/fsutil"
	"github.com/powerpower2005/gakinn/internal/i18n"
	"github.com/powerpower2005/gakinn/internal/record"
	"github.com/powerpower2005/gakinn/internal/source"
	"github.com/powerpower2005/gakinn/internal/storage"
	"github.com/powerpower2005/gakinn/internal/version"
	"go.yaml.in/yaml/v3"
)

type selection struct {
	Name, Project string
	Version       yaml.Node
	Artifacts     []config.Selector
}
type recipe struct {
	Product    string
	Version    yaml.Node
	Revision   yaml.Node
	Components []selection
}

func policy(l record.Lock, p config.Policy) error {
	if p.Mode != "" && p.Mode != l.Mode {
		return i18n.Errorf("%w: required revisionMode %s", record.Conflict, p.Mode)
	}
	var problems []error
	for _, r := range p.Required {
		i := slices.IndexFunc(l.Components, func(c record.Component) bool { return c.Name == r.Name })
		if i < 0 {
			problems = append(problems, i18n.Errorf("missing required component %s", r.Name))
			continue
		}
		c := l.Components[i]
		if r.Project != "" && c.Project != r.Project {
			problems = append(problems, i18n.Errorf("%s requires project %s", c.Name, r.Project))
		}
		for _, q := range r.Artifacts {
			if !slices.ContainsFunc(c.Artifacts, func(a record.Artifact) bool { return a.Name == q.Name && a.Platform == q.Platform }) {
				problems = append(problems, i18n.Errorf("%s requires %s/%s", c.Name, q.Name, q.Platform))
			}
		}
	}
	return errors.Join(problems...)
}
func selectBuild(b record.Record, name string, items []config.Selector) (record.Component, error) {
	c := record.Component{Name: name, Project: b.Project, Version: b.Version, Revision: b.Revision, Base: b.Base, Git: b.Git, CreatedAt: b.CreatedAt, PublishedAt: b.PublishedAt, CI: b.CI}
	for _, q := range items {
		i := slices.IndexFunc(b.Artifacts, func(a record.Artifact) bool { return a.Name == q.Name && a.Platform == q.Platform })
		if i < 0 {
			return c, i18n.Errorf("%w: %s missing %s/%s", record.NotFound, name, q.Name, q.Platform)
		}
		c.Artifacts = append(c.Artifacts, b.Artifacts[i])
	}
	return c, nil
}
func sum(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func Compose(c *config.Config, input, output string) (string, error) {
	b, e := os.ReadFile(input)
	if e != nil {
		return "", e
	}
	var f recipe
	d := yaml.NewDecoder(bytes.NewReader(b))
	d.KnownFields(true)
	if e = d.Decode(&f); e != nil {
		return "", e
	}
	if d.Decode(new(any)) != io.EOF || !version.Name.MatchString(f.Product) || f.Version.Tag != "!!str" || !version.Valid(f.Version.Value) || len(f.Components) == 0 {
		return "", errors.New("invalid product recipe, quote versions")
	}
	l := record.Lock{Mode: "auto", Product: record.Product{SchemaVersion: 1, Product: f.Product, Version: f.Version.Value, CreatedAt: time.Now().UTC(), Revision: 1}}
	if f.Revision.Kind != 0 {
		if f.Revision.Tag != "!!int" || f.Revision.Decode(&l.Revision) != nil || l.Revision == 0 {
			return "", errors.New("revision must be a positive integer")
		}
		l.Mode = "manual"
	}
	var keys [][2]string
	for _, x := range f.Components {
		if !version.Name.MatchString(x.Project) || x.Version.Tag != "!!str" || !version.Valid(x.Version.Value) {
			return "", i18n.Errorf("invalid build selection %s", x.Name)
		}
		keys = append(keys, [2]string{x.Project, x.Version.Value})
	}
	id, p, builds, e := storage.ProductInputs(c.Store, f.Product, keys)
	if e != nil {
		return "", e
	}
	l.SourceID = id
	for i, x := range f.Components {
		comp, e := selectBuild(builds[i], x.Name, x.Artifacts)
		if e != nil {
			return "", e
		}
		l.Components = append(l.Components, comp)
	}
	l.Sort()
	if e = l.Validate(); e != nil {
		return "", e
	}
	if e = policy(l, c.Policies[f.Product]); e != nil {
		return "", e
	}
	if p.Mode != "" && p.Mode != l.Mode {
		return "", record.Conflict
	}
	if output == "" && !c.Preview {
		return "", errors.New("-o required")
	}
	if output != "" {
		protected := []string{input}
		for _, o := range c.Outputs {
			protected = append(protected, o.Path, o.Template)
		}
		if e = c.CheckOutput(output, protected...); e != nil {
			return "", e
		}
		if _, _, e = existingLock(output); e != nil {
			return "", e
		}
	}
	if l.Mode == "auto" {
		if c.Store.Type == "git" && c.Counter.Type == "local" && !c.Single {
			return "", errors.New("local product counter requires single-writer")
		}
		_, run, _, e := source.Resolve(c.Source, c.PRBranch, c.RunEnv, c.SourcePlugin, false)
		if e != nil {
			return "", e
		}
		expected := ""
		if p.Issuer != nil {
			if p.Issuer.Type != c.Counter.Type || p.Issuer.Scope != "product" {
				return "", record.CounterMismatch
			}
			expected = p.Issuer.ID
		}
		l.Issuer, l.Revision, e = storage.Reserve(c.Counter, f.Product, l.Version, run, l.Selection(), expected)
		if e != nil {
			return "", e
		}
	}
	if c.Preview {
		return fmt.Sprintf(c.Language.Text("preview: %s %s (%d components, %s, unconfirmed)"), f.Product, l.Version, len(l.Components), l.Mode), nil
	}
	if e = p.Check(l.Mode, l.Issuer); e != nil {
		return "", e
	}
	var result string
	e = fsutil.Locked(output, true, func() error {
		previous, old, err := existingLock(output)
		if err != nil {
			return err
		}
		if previous != nil && old.PublishedAt == nil && !old.CreatedAt.IsZero() && old.SourceID == id && old.Mode == l.Mode && old.Issuer == l.Issuer && old.Product.Same(l.Product) {
			result = sum(previous)
			return nil
		}
		raw, e := json.MarshalIndent(l, "", "  ")
		if e != nil {
			return e
		}
		raw = append(raw, '\n')
		result = sum(raw)
		return fsutil.Write(output, raw)
	})
	return result, e
}
func existingLock(path string) ([]byte, record.Lock, error) {
	var l record.Lock
	b, e := os.ReadFile(path)
	if os.IsNotExist(e) {
		return nil, l, nil
	}
	if e != nil {
		return nil, l, e
	}
	if e = fsutil.Decode(path, b, &l); e != nil {
		return nil, l, e
	}
	if e = l.Validate(); e != nil {
		return nil, l, e
	}
	if l.SourceID == "" || l.PublishedAt != nil {
		return nil, l, errors.New("expected product lock")
	}
	if e = (storage.ProductPolicy{}).Check(l.Mode, l.Issuer); e != nil {
		return nil, l, e
	}
	return b, l, nil
}
func PublishProduct(c *config.Config, path, expected string) (string, error) {
	b, e := os.ReadFile(path)
	if e != nil {
		return "", e
	}
	if len(expected) != 64 || !strings.EqualFold(sum(b), expected) {
		return "", i18n.Errorf("%w: --expected-sha256 mismatch or missing", record.Conflict)
	}
	var l record.Lock
	if e = fsutil.Decode(path, b, &l); e != nil {
		return "", e
	}
	if l.PublishedAt != nil || l.SourceID == "" {
		return "", errors.New("expected product lock")
	}
	if e = l.Validate(); e != nil {
		return "", e
	}
	l.Sort()
	if e = policy(l, c.Policies[l.Product.Product]); e != nil {
		return "", e
	}
	var keys [][2]string
	for _, x := range l.Components {
		keys = append(keys, [2]string{x.Project, x.Version})
	}
	// Check the target first so a different, empty Store cannot masquerade as a missing component.
	if c.Store.External == nil {
		meta, err := storage.Info(c.Store, false, false)
		if err != nil {
			return "", err
		}
		if meta.StoreID != l.SourceID {
			return "", record.StoreMismatch
		}
	}
	id, p, builds, e := storage.ProductInputs(c.Store, l.Product.Product, keys)
	if e != nil {
		return "", e
	}
	if id != l.SourceID {
		return "", record.StoreMismatch
	}
	if e = p.Check(l.Mode, l.Issuer); e != nil {
		return "", e
	}
	for i, x := range l.Components {
		var selectors []config.Selector
		for _, a := range x.Artifacts {
			selectors = append(selectors, config.Selector{Name: a.Name, Platform: a.Platform})
		}
		original, err := selectBuild(builds[i], x.Name, selectors)
		if err != nil || !reflect.DeepEqual(original, x) {
			return "", i18n.Errorf("%w: component %s differs from source", record.Conflict, x.Name)
		}
	}
	if l.Mode == "auto" && c.Store.Type == "git" && l.Type == "local" && !c.Single {
		return "", errors.New("local product counter requires single-writer")
	}
	target := c.Store
	var plan storage.Plan
	if c.Preview {
		target.Plan = &plan
	}
	if e = storage.PutProduct(target, l); e != nil {
		return "", e
	}
	if c.Preview {
		return c.Language.Text("preview: ") + l.Version + " " + plan.Describe(c.Language), nil
	}
	return l.Version, nil
}

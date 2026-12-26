// Package config parses the .gakinn.yaml.
package config

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/powerpower2005/gakinn/internal/fsutil"
	"github.com/powerpower2005/gakinn/internal/i18n"
	"github.com/powerpower2005/gakinn/internal/plugin"
	"github.com/powerpower2005/gakinn/internal/source"
	"github.com/powerpower2005/gakinn/internal/storage"
	"github.com/powerpower2005/gakinn/internal/version"
	"go.yaml.in/yaml/v3"
)

type Config struct {
	Language                                    i18n.Language // Runtime presentation only.
	File, Project, Base, Format, Record, RunEnv string
	Counter, Store                              storage.Target
	Scope, Strategy, Source, PRBranch           string
	Single, Preview                             bool
	Policies                                    map[string]Policy
	Bump                                        string
	Rules                                       []Rule
	Outputs                                     []Output
	Exporters                                   map[string]plugin.Spec
	SourcePlugin, BumpPlugin                    *plugin.Spec
	doc                                         yaml.Node
}

// SetLanguage applies the display preference to bundled and external commands.
func (c *Config) SetLanguage(lang i18n.Language) {
	c.Language = lang
	for _, s := range []*plugin.Spec{c.SourcePlugin, c.BumpPlugin, c.Counter.External, c.Store.External} {
		if s != nil {
			s.Language = lang
		}
	}
	for k, s := range c.Exporters {
		s.Language = lang
		c.Exporters[k] = s
	}
}

func Path(explicit string) (string, error) {
	if explicit == "" {
		explicit = filepath.Join(source.Root(), ".gakinn.yaml")
	}
	return filepath.Abs(explicit)
}

func mapping(n *yaml.Node, allowed string) (map[string]*yaml.Node, error) {
	if n.Kind != yaml.MappingNode {
		return nil, i18n.Errorf("expected YAML mapping at line %d", n.Line)
	}
	out := map[string]*yaml.Node{}
	for i := 0; i < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		if k.Tag != "!!str" || !slices.Contains(strings.Fields(allowed), k.Value) {
			return nil, i18n.Errorf("unknown or unsupported option %q at line %d", k.Value, k.Line)
		}
		if out[k.Value] != nil {
			return nil, i18n.Errorf("duplicate option %q", k.Value)
		}
		out[k.Value] = v
	}
	return out, nil
}

func InCI() bool {
	return (os.Getenv("CI") != "" && os.Getenv("CI") != "false") || len(source.Detect()) > 0
}

func Load(path string, required bool) (*Config, error) {
	c := &Config{File: path, Format: version.DefaultFormat, Scope: "project"}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) && !required {
		data = []byte("{}")
		err = nil
	}
	if err != nil {
		return nil, err
	}
	d := yaml.NewDecoder(bytes.NewReader(data))
	if err = d.Decode(&c.doc); err != nil {
		return nil, i18n.Errorf("invalid YAML: %w", err)
	}
	if d.Decode(new(yaml.Node)) != io.EOF {
		return nil, fmt.Errorf("expected a single YAML document")
	}
	root, err := mapping(c.doc.Content[0], "project base format record source counter store latest recovery productPolicies bump outputs exporters")
	if err != nil {
		return nil, err
	}
	var problem error
	str := func(m map[string]*yaml.Node, key, def string) string {
		n := m[key]
		if n == nil {
			return def
		}
		if n.Kind != yaml.ScalarNode || n.Tag != "!!str" || strings.TrimSpace(n.Value) == "" {
			problem = i18n.Errorf("%s must be a string", key)
		}
		return n.Value
	}
	resolve := func(s string) string {
		if filepath.IsAbs(s) {
			return filepath.Clean(s)
		}
		return filepath.Join(filepath.Dir(path), s)
	}
	c.Project = str(root, "project", "")
	if c.Project != "" && !version.Name.MatchString(c.Project) {
		return nil, fmt.Errorf("invalid project name")
	}
	c.Base = str(root, "base", "")
	if c.Base != "" {
		if _, err = version.Parse(c.Base); err != nil {
			return nil, err
		}
	}
	c.Format = str(root, "format", c.Format)
	c.Record = resolve(str(root, "record", "version.json"))
	if err = c.options(root, resolve); err != nil {
		return nil, err
	}
	if n := root["latest"]; n != nil {
		m, e := mapping(n, "strategy")
		if e != nil {
			return nil, e
		}
		c.Strategy = str(m, "strategy", "")
		if c.Strategy != "published" && c.Strategy != "revision" {
			return nil, fmt.Errorf("invalid latest.strategy")
		}
	}
	if problem != nil {
		return nil, problem
	}
	if strings.EqualFold(c.Record, path) {
		return nil, fmt.Errorf("record must not replace the configuration")
	}
	for _, dir := range []string{c.Counter.Dir, c.Store.Dir, c.Store.Recovery} {
		if dir == "" {
			continue
		}
		if inside(dir, path) || inside(dir, c.Record) {
			return nil, fmt.Errorf("use a dedicated data directory outside config and record files")
		}
	}
	if overlap(c.Counter.Dir, c.Store.Dir) || overlap(c.Counter.Dir, c.Store.Recovery) || overlap(c.Store.Dir, c.Store.Recovery) {
		return nil, fmt.Errorf("use separate counter and store directories")
	}
	return c, nil
}

func inside(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && (rel == "." || filepath.IsLocal(rel))
}

// SetBase edits the YAML node so unrelated fields and comments survive a bump.
func (c *Config) SetBase(base string) error {
	n := c.doc.Content[0]
	var value *yaml.Node
	for i := 0; i < len(n.Content); i += 2 {
		if n.Content[i].Value == "base" {
			value = n.Content[i+1]
		}
	}
	if value == nil {
		value = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Style: yaml.DoubleQuotedStyle}
		n.Content = append(n.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "base"}, value)
	}
	value.Value = base
	var b bytes.Buffer
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	if err := enc.Encode(n); err != nil {
		return err
	}
	if err := enc.Close(); err != nil {
		return err
	}
	return fsutil.Write(c.File, b.Bytes())
}

type Rule struct{ Branch, Increment string }
type Output struct{ Template, Path string }
type Selector struct{ Name, Platform string }
type Requirement struct {
	Name, Project string
	Artifacts     []Selector
}

func (r *Requirement) UnmarshalYAML(n *yaml.Node) error {
	if n.Tag == "!!str" {
		r.Name = n.Value
		return nil
	}
	type plain Requirement
	if err := strict(n, (*plain)(r)); err != nil {
		return err
	}
	if !version.Name.MatchString(r.Project) {
		return fmt.Errorf("invalid required project")
	}
	return nil
}

type Policy struct {
	Mode     string        `yaml:"revisionMode"`
	Required []Requirement `yaml:"requiredComponents"`
}

func overlap(a, b string) bool { return a != "" && b != "" && (inside(a, b) || inside(b, a)) }
func strict(n *yaml.Node, v any) error {
	b, e := yaml.Marshal(n)
	if e != nil {
		return e
	}
	d := yaml.NewDecoder(bytes.NewReader(b))
	d.KnownFields(true)
	return d.Decode(v)
}
func spec(kind string, n *yaml.Node) (plugin.Spec, error) {
	var o map[string]any
	if e := n.Decode(&o); e != nil {
		return plugin.Spec{}, e
	}
	t, _ := o["type"].(string)
	if !version.Name.MatchString(t) {
		return plugin.Spec{}, i18n.Errorf("missing or invalid %s type", kind)
	}
	delete(o, "type")
	s := plugin.Spec{Kind: kind, Type: t, Options: o}
	if x, ok := o["timeout"]; ok {
		v, e := time.ParseDuration(fmt.Sprint(x))
		if e != nil || v <= 0 {
			return s, i18n.Errorf("invalid %s timeout", kind)
		}
		s.Timeout = v
		delete(o, "timeout")
	}
	return s, nil
}
func (c *Config) options(root map[string]*yaml.Node, resolve func(string) string) error {
	recovery := ""
	if n := root["recovery"]; n != nil {
		var opt struct{ Path string }
		if strict(n, &opt) != nil || opt.Path == "" {
			return fmt.Errorf("invalid recovery path")
		}
		recovery = resolve(opt.Path)
	}
	c.Source = "auto"
	if n := root["source"]; n != nil {
		if n.Tag == "!!str" {
			c.Source = n.Value
		} else {
			s, e := spec("source", n)
			if e != nil {
				return e
			}
			c.Source = s.Type
			if v, ok := s.Options["run-id-env"]; ok {
				c.RunEnv, _ = v.(string)
				if c.RunEnv == "" {
					return fmt.Errorf("invalid run-id-env")
				}
				delete(s.Options, "run-id-env")
			}
			if source.Builtin(s.Type) {
				if _, e = mapping(n, "type run-id-env pr-branch"); e != nil {
					return e
				}
				if v, ok := s.Options["pr-branch"]; ok {
					c.PRBranch, _ = v.(string)
					if c.PRBranch != "head" && c.PRBranch != "base" {
						return fmt.Errorf("invalid pr-branch")
					}
				}
			} else {
				c.SourcePlugin = &s
			}
		}
		if !version.Name.MatchString(c.Source) {
			return fmt.Errorf("invalid source")
		}
		if !source.Builtin(c.Source) && c.SourcePlugin == nil {
			c.SourcePlugin = &plugin.Spec{Kind: "source", Type: c.Source}
		}
	}
	if !InCI() {
		c.Counter = storage.Target{Type: "local", Dir: resolve(".gakinn/counter"), Recovery: recovery}
	}
	c.Store.Recovery = recovery
	for _, kind := range []string{"counter", "store"} {
		n := root[kind]
		if n == nil {
			continue
		}
		s, e := spec(kind, n)
		if e != nil {
			return e
		}
		dest := &c.Store
		keys := "type"
		def := ".gakinn/store"
		if kind == "counter" {
			dest = &c.Counter
			keys += " scope"
			def = ".gakinn/counter"
			if x, ok := s.Options["scope"]; ok {
				c.Scope, _ = x.(string)
				delete(s.Options, "scope")
			}
			if c.Scope != "project" && c.Scope != "branch" {
				return fmt.Errorf("invalid counter scope")
			}
			if s.Type == "none" {
				if len(n.Content) != 2 {
					return fmt.Errorf("counter none takes no options")
				}
				*dest = storage.Target{}
				continue
			}
		}
		*dest = storage.Target{Type: s.Type, Recovery: recovery}
		switch s.Type {
		case "file", "local":
			if (s.Type == "file") != (kind == "store") {
				return i18n.Errorf("invalid %s type", kind)
			}
			if kind == "counter" {
				keys += " single-writer"
				if v, ok := s.Options["single-writer"]; ok {
					var valid bool
					c.Single, valid = v.(bool)
					if !valid {
						return fmt.Errorf("single-writer must be boolean")
					}
				}
			}
			keys += " path"
			if x, ok := s.Options["path"]; ok {
				def, _ = x.(string)
				if def == "" {
					return fmt.Errorf("invalid path")
				}
			}
			dest.Dir = resolve(def)
		case "git":
			keys += " remote retry"
			dest.Remote = "origin"
			if x, ok := s.Options["remote"]; ok {
				dest.Remote, _ = x.(string)
				if dest.Remote == "" {
					return fmt.Errorf("invalid remote")
				}
				if strings.HasPrefix(dest.Remote, ".") || !strings.Contains(dest.Remote, ":") && strings.ContainsAny(dest.Remote, "/\\") {
					dest.Remote = resolve(dest.Remote)
				}
			}
			if x, ok := s.Options["retry"]; ok {
				m, ok := x.(map[string]any)
				if !ok || len(m) == 0 {
					return fmt.Errorf("invalid retry")
				}
				for k, v := range m {
					switch k {
					case "maxAttempts":
						dest.Attempts, _ = v.(int)
						if dest.Attempts <= 0 {
							return fmt.Errorf("invalid maxAttempts")
						}
					case "timeout":
						raw, _ := v.(string)
						dest.Timeout, e = time.ParseDuration(raw)
						if e != nil || !regexp.MustCompile("^[1-9][0-9]*(ms|s|m|h)$").MatchString(raw) {
							return fmt.Errorf("invalid timeout")
						}
					default:
						return i18n.Errorf("invalid retry option %s", k)
					}
				}
			}
		default:
			dest.External = &s
			continue
		}
		if _, e = mapping(n, keys); e != nil {
			return e
		}
	}
	if n := root["productPolicies"]; n != nil {
		if e := strict(n, &c.Policies); e != nil {
			return e
		}
		for name, p := range c.Policies {
			if !version.Name.MatchString(name) || p.Mode != "" && p.Mode != "auto" && p.Mode != "manual" || p.Required != nil && len(p.Required) == 0 {
				return i18n.Errorf("invalid policy %s", name)
			}
			seen := map[string]bool{}
			for _, r := range p.Required {
				if !version.Name.MatchString(r.Name) || seen[r.Name] {
					return i18n.Errorf("invalid required component %s", r.Name)
				}
				seen[r.Name] = true
				for i, a := range r.Artifacts {
					if !version.Valid(a.Name) || !version.Valid(a.Platform) || slices.Contains(r.Artifacts[:i], a) {
						return fmt.Errorf("invalid required artifact")
					}
				}
			}
		}
	}
	if n := root["bump"]; n != nil {
		s, e := spec("bump", n)
		if e != nil {
			return e
		}
		c.Bump = s.Type
		if s.Type == "branch" {
			m, e := mapping(n, "type rules")
			if e != nil || m["rules"] == nil || strict(m["rules"], &c.Rules) != nil || len(c.Rules) == 0 {
				return fmt.Errorf("invalid branch rules")
			}
			seen := map[string]bool{}
			for _, rule := range c.Rules {
				if _, err := path.Match(rule.Branch, ""); err != nil || rule.Branch == "" || seen[rule.Branch] {
					return i18n.Errorf("invalid or duplicate branch pattern %q", rule.Branch)
				}
				if !slices.Contains([]string{"major", "minor", "patch", "none"}, rule.Increment) {
					return i18n.Errorf("invalid increment %q", rule.Increment)
				}
				seen[rule.Branch] = true
			}
		} else {
			c.BumpPlugin = &s
		}
	}
	if n := root["outputs"]; n != nil {
		if e := strict(n, &c.Outputs); e != nil {
			return e
		}
		for i, o := range c.Outputs {
			if o.Template == "" || o.Path == "" {
				return fmt.Errorf("invalid output")
			}
			dst := resolve(o.Path)
			for _, p := range []string{c.File, c.Record, resolve(o.Template), c.Counter.Dir, c.Store.Dir, recovery} {
				if p != "" && inside(p, dst) {
					return i18n.Errorf("unsafe output %s", dst)
				}
			}
			c.Outputs[i] = Output{resolve(o.Template), dst}
		}
	}
	if n := root["exporters"]; n != nil {
		var items map[string]yaml.Node
		if e := n.Decode(&items); e != nil {
			return e
		}
		c.Exporters = map[string]plugin.Spec{}
		for name, v := range items {
			s, e := spec("exporter", &v)
			if e != nil {
				return e
			}
			c.Exporters[name] = s
		}
	}
	return nil
}
func (c *Config) DryRun() { c.Preview = true; c.Counter.Preview = true; c.Store.Preview = true }

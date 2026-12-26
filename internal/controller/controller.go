package controller

import (
	"encoding/json"
	"errors"
	"log"
	"os"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/powerpower2005/gakinn/internal/i18n"
	"github.com/powerpower2005/gakinn/internal/kube"
	"github.com/powerpower2005/gakinn/internal/record"
	"github.com/powerpower2005/gakinn/internal/storage"
	"github.com/powerpower2005/gakinn/internal/version"
	"go.yaml.in/yaml/v3"
)

type History struct {
	Mode        string
	Limit, Days int
	From        time.Time
	Preserve    *bool `yaml:"preserveLatest"`
}
type Settings struct {
	Interval           time.Duration
	Full               time.Duration `yaml:"fullResyncInterval"`
	Products, Projects []string
	History            History
	Pinned             struct{ Products, Projects map[string][]string }
	Cleanup            struct{ Enabled bool }
}
type Config struct {
	Store struct {
		Type, Remote string
		Secret       string `yaml:"credentialsSecretRef"`
	}
	Sync Settings
}
type subject struct {
	kind, name string
	pins       []string
}

func (c Config) targets() []subject {
	var out []subject
	for _, name := range c.Sync.Products {
		out = append(out, subject{"product", name, c.Sync.Pinned.Products[name]})
	}
	for _, name := range c.Sync.Projects {
		out = append(out, subject{"build", name, c.Sync.Pinned.Projects[name]})
	}
	return out
}
func Read(path string) (Config, error) {
	b, e := os.ReadFile(path)
	if e != nil {
		return Config{}, e
	}
	return Parse(string(b))
}
func Parse(text string) (Config, error) {
	var c Config
	d := yaml.NewDecoder(strings.NewReader(text))
	d.KnownFields(true)
	c.Sync.Interval = time.Minute
	c.Sync.Full = 24 * time.Hour
	c.Sync.History.Mode = "all"
	if e := d.Decode(&c); e != nil {
		return c, e
	}
	return c, c.validate()
}
func (c Config) validate() error {
	s := c.Sync
	h := s.History
	if c.Store.Type != "git" || c.Store.Remote == "" || s.Interval <= 0 || s.Full <= 0 || len(c.targets()) == 0 {
		return errors.New("require Git, positive intervals and at least one subscription")
	}
	if !slices.Contains([]string{"all", "latest", "since", "period"}, h.Mode) || (h.Mode == "latest") != (h.Limit > 0) || (h.Mode == "period") != (h.Days > 0) || (h.Mode == "since") == h.From.IsZero() || h.Limit < 0 || h.Days < 0 || h.Days > 106751 {
		return errors.New("invalid history mode/options")
	}
	check := func(names []string, pins map[string][]string) error {
		for i, n := range names {
			if !version.Name.MatchString(n) || slices.Contains(names[:i], n) {
				return i18n.Errorf("invalid subscription %s", n)
			}
		}
		for n, versions := range pins {
			if !slices.Contains(names, n) {
				return i18n.Errorf("pin without subscription %s", n)
			}
			for _, v := range versions {
				if !version.Valid(v) || v == "latest" {
					return errors.New("pin an exact version")
				}
			}
		}
		return nil
	}
	if e := check(s.Products, s.Pinned.Products); e != nil {
		return e
	}
	return check(s.Projects, s.Pinned.Projects)
}

// Select in publication order, then union latest pointers and explicit pins.
func (h History) selectRows(rows []storage.Row, pins []string, now time.Time) ([]storage.Row, error) {
	want := map[string]bool{}
	for _, v := range pins {
		want[v] = true
	}
	since := h.From
	if h.Mode == "period" {
		since = now.Add(-time.Duration(h.Days) * 24 * time.Hour)
	}
	var selected []storage.Row
	for i, r := range rows {
		if !since.IsZero() && r.Published.IsZero() {
			return nil, errors.New("missing publishedAt")
		}
		if want[r.Version] || r.Latest && (h.Preserve == nil || *h.Preserve) || h.Mode == "all" || h.Mode == "latest" && i < h.Limit || !since.IsZero() && !r.Published.Before(since) {
			selected = append(selected, r)
		}
		delete(want, r.Version)
	}
	missing := []string{}
	for v := range want {
		missing = append(missing, v)
	}
	sort.Strings(missing)
	for _, v := range missing {
		selected = append(selected, storage.Row{Version: v})
	}
	return selected, nil
}

type failure struct {
	Reason   string
	Attempts int
	Next     time.Time
}
type progress struct {
	Delta                 bool
	StoreID, Head, Config string
	Checked, Full         time.Time
	Last                  uint64
	Pending               map[string]failure
	WorkHead              string
	WorkAt                time.Time
	Offset                int
	Rescan                bool
	Ranges, WorkRanges    []span
	WorkFull              bool
}
type Runner struct {
	Language                i18n.Language
	Config                  Config
	Cluster                 *kube.Cluster
	StateName, Installation string
	Reload                  func() (Config, error)
}

func (r Runner) target() storage.Target {
	return storage.Target{Type: "git", Remote: r.Config.Store.Remote, Timeout: 5 * time.Minute}
}
func (r Runner) Run() error {
	if e := r.Config.validate(); e != nil {
		return e
	}
	r.Cluster.Refresh()
	cm, e := r.Cluster.State(r.StateName, nil)
	if e != nil {
		return e
	}
	var meta kube.Metadata
	if e = json.Unmarshal(cm.Meta, &meta); e != nil || meta.UID == "" || meta.ResourceVersion == "" {
		return errors.New("invalid checkpoint ConfigMap metadata")
	}
	r.Installation += "/" + meta.UID
	if cm.Data == nil {
		cm.Data = map[string]string{}
	}
	var state map[string]*progress
	if b := cm.Data["progress.json"]; b != "" {
		if e = json.Unmarshal([]byte(b), &state); e != nil {
			return e
		}
	}
	if state == nil {
		state = map[string]*progress{}
	}
	save := func() error {
		b, e := json.Marshal(state)
		if e != nil {
			return e
		}
		if len(b) > 900000 {
			return i18n.Errorf("%w: checkpoint exceeds budget", errSave)
		}
		cm.Data["progress.json"] = string(b)
		cm, e = r.Cluster.State(r.StateName, &cm)
		if e != nil {
			return i18n.Errorf("%w: %w", errSave, e)
		}
		return nil
	}
	cfg := fingerprint(r.Config)
	targets := r.Config.targets()
	active := map[string]bool{}
	for _, s := range targets {
		active[s.kind+"/"+s.name] = true
	}
	return storage.WithView(r.target(), "", func(tip storage.View) error {
		now := time.Now().UTC()
		// Validate every retained trust point before dropping subscriptions or
		// discarding page offsets. A new URL may point to an older mirror.
		checked := map[string]bool{"": true}
		for k, p := range state {
			if p == nil {
				return record.Recovery
			}
			if p.StoreID != "" && p.StoreID != tip.StoreID {
				return record.StoreMismatch
			}
			for _, head := range []string{p.Head, p.WorkHead} {
				if !checked[head] {
					if err := tip.CheckAncestor(head); err != nil {
						return err
					}
					checked[head] = true
				}
			}
			if !active[k] {
				delete(state, k)
			}
		}
		// A blocked Kind retains its own snapshot. Other subscriptions can advance.
		var issues []error
		for _, s := range targets {
			key := s.kind + "/" + s.name
			p := state[key]
			if p == nil || p.Config != cfg {
				p = &progress{Config: cfg, StoreID: tip.StoreID}
				state[key] = p
			}
			err := tip.At(p.WorkHead, func(v storage.View) error {
				if err := v.CheckAncestor(p.Head); err != nil {
					return err
				}
				return r.sync(v, s, p, now, save)
			})
			if err != nil {
				issues = append(issues, i18n.Errorf("%s/%s: %w", s.kind, s.name, err))
				if cm.Data == nil || errors.Is(err, errSave) {
					break
				}
			}
		}
		return errors.Join(issues...)
	})
}
func (r Runner) sync(v storage.View, s subject, p *progress, now time.Time, save func() error) error {
	if p.Pending == nil {
		p.Pending = map[string]failure{}
	}
	if p.WorkHead == "" {
		full := p.Full.IsZero() || now.Sub(p.Full) >= r.Config.Sync.Full || p.Rescan
		if !full && len(p.Pending) == 0 && len(p.Ranges) == 0 && r.Config.Sync.History.Mode != "period" {
			changed, err := v.Changed(p.Head, s.kind, s.name)
			if err != nil {
				return err
			}
			if !changed {
				if p.Head == v.Head {
					return nil
				}
				p.Head = v.Head
				p.Checked = now
				return save()
			}
		}
		p.WorkHead = v.Head
		p.WorkAt = now
		p.WorkFull = full
		p.Offset = 0
		p.WorkRanges, p.Ranges = p.Ranges, nil
		p.Rescan = false
		if e := save(); e != nil {
			return e
		}
	}
	if p.WorkHead != v.Head {
		return record.Recovery
	}
	full := p.WorkFull || p.Full.IsZero()
	// Only new rows can join an unchanged "all" or "latest" subscription.
	// Persist the choice across pages so retry bookkeeping cannot shift offsets.
	if p.Offset == 0 {
		p.Delta = !full && len(s.pins) == 0 && len(p.Pending) == 0 && len(p.WorkRanges) == 0 && (r.Config.Sync.History.Mode == "all" || r.Config.Sync.History.Mode == "latest")
	}
	after := uint64(0)
	if p.Delta {
		after = p.Last
	}
	rows, e := v.RowsAfter(s.kind, s.name, after)
	if e != nil {
		return e
	}
	last := after
	if len(rows) > 0 {
		last = rows[0].Sequence
	}
	if last < p.Last {
		return record.Recovery
	}
	chosen, e := r.Config.Sync.History.selectRows(rows, s.pins, p.WorkAt)
	if e != nil {
		return e
	}
	keep := map[string]bool{}
	for _, x := range chosen {
		keep[x.Version] = true
	}
	for id := range p.Pending {
		if !keep[id] {
			delete(p.Pending, id)
		}
	}
	if p.Offset < 0 || p.Offset > len(chosen) {
		return errors.New("invalid saved page")
	}

	created, checked, failed := 0, 0, 0
	for i := p.Offset; i < len(chosen); i++ {
		x := chosen[i]
		retry, exists := p.Pending[x.Version]
		if full || inRanges(p.WorkRanges, x.Sequence) || exists && !retry.Next.After(now) || !exists && (x.Sequence > p.Last || x.Sequence == 0) {
			checked++
			data, e := v.Record(s.kind, s.name, x.Version)
			if e == nil {
				var obj kube.Resource
				obj, e = kube.New(r.Cluster.Namespace, s.kind, data)
				if e == nil {
					obj.Meta.Annotations = map[string]string{"gakinn.io/installation": r.Installation, "gakinn.io/store-id": v.StoreID}
					var added bool
					added, e = kube.Ensure(r.Cluster, obj)
					if added {
						created++
					}
				}
			}
			if errors.Is(e, kube.Common) {
				return e
			}
			if e == nil {
				delete(p.Pending, x.Version)
			} else {
				failed++
				retry.Attempts++
				retry.Reason = "failed"
				if errors.Is(e, record.Conflict) {
					retry.Reason = "conflict"
				} else if errors.Is(e, record.NotFound) {
					retry.Reason = "missing"
				}
				retry.Next = now.Add(min(time.Hour, time.Minute<<min(6, retry.Attempts-1)))
				p.Pending[x.Version] = retry
				log.Printf("%s %s %s: %v", s.kind, s.name, x.Version, r.Language.Message(e))
			}
		}
		if (i+1)%100 == 0 {
			p.Offset = i + 1
			p.compact(chosen)
			if e = save(); e != nil {
				return e
			}
		}
	}
	p.WorkRanges = nil
	p.WorkFull = false
	p.Delta = false
	p.Head = v.Head
	p.Last = last
	p.Checked = p.WorkAt
	if full {
		p.Full = p.WorkAt
	}
	p.Offset = 0
	p.WorkHead = ""
	p.WorkAt = time.Time{}
	p.compact(chosen)
	if e = save(); e != nil {
		return e
	}
	log.Printf(r.Language.Text("%s %s checked=%d created=%d failed=%d pending=%d rescan=%t"), s.kind, s.name, checked, created, failed, len(p.Pending), p.Rescan)
	if r.Config.Sync.Cleanup.Enabled && full && !p.Rescan && len(p.Ranges) == 0 && len(p.Pending) == 0 && failed == 0 {
		return r.cleanup(v, s, keep, last)
	}
	return nil
}
func (r Runner) cleanup(v storage.View, s subject, keep map[string]bool, last uint64) error {
	if r.Installation == "" {
		return errors.New("missing installation identity")
	}
	return r.Cluster.List(s.kind+"versions", func(obj kube.Resource) error {
		a := obj.Meta.Annotations
		if a["gakinn.io/installation"] != r.Installation || a["gakinn.io/store-id"] != v.StoreID {
			return nil
		}
		var id struct{ Project, Product, Version string }
		if e := json.Unmarshal(obj.Spec, &id); e != nil {
			return e
		}
		if keep[id.Version] || s.kind == "product" && id.Product != s.name || s.kind == "build" && id.Project != s.name {
			return nil
		}
		return storage.WithView(r.target(), v.Head, func(cur storage.View) error {
			if cur.StoreID != v.StoreID {
				return record.StoreMismatch
			}
			rows, e := cur.Rows(s.kind, s.name)
			if e != nil {
				return e
			}
			if len(rows) == 0 || rows[0].Sequence != last {
				return errors.New("selection changed, defer cleanup")
			}
			selected, e := r.Config.Sync.History.selectRows(rows, s.pins, time.Now().UTC())
			if e != nil {
				return e
			}
			for _, x := range selected {
				if x.Version == id.Version || x.Sequence == 0 {
					return nil
				}
			}
			raw, e := cur.Record(s.kind, s.name, id.Version)
			if e != nil {
				return e
			}
			expected, e := kube.New(r.Cluster.Namespace, s.kind, raw)
			if e != nil {
				return e
			}
			if !expected.Equal(obj) || !strings.HasSuffix(obj.Kind, "Version") {
				return record.Conflict
			}
			changed, err := cur.Changed(v.Head, s.kind, s.name)
			if err != nil {
				return err
			}
			if changed {
				return errors.New("subscription index changed, defer cleanup")
			}
			if e = r.checkConfig(); e != nil {
				return e
			}
			return r.Cluster.Delete(obj)
		})
	})
}

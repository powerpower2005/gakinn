package storage

import (
	"errors"
	"os"
	"slices"
	"strconv"
	"time"

	"github.com/powerpower2005/gakinn/internal/i18n"
	"github.com/powerpower2005/gakinn/internal/record"
	"github.com/powerpower2005/gakinn/internal/version"
)

type Policy struct {
	Project  string         `json:"project"`
	Strategy string         `json:"latestStrategy"`
	Last     uint64         `json:"lastSequence"`
	Issuer   *record.Issuer `json:"issuer,omitempty"`
}
type Entry struct {
	Sequence uint64        `json:"sequence"`
	Record   record.Record `json:"record"`
}
type Summary struct {
	Sequence  uint64    `json:"sequence,omitempty"`
	Version   string    `json:"version"`
	Revision  uint64    `json:"revision,omitempty"`
	Branch    string    `json:"branch"`
	Published time.Time `json:"publishedAt,omitzero"`
}
type pointer struct {
	Project  string `json:"project"`
	Branch   string `json:"branch"`
	Version  string `json:"version"`
	Revision uint64 `json:"revision,omitempty"`
	Sequence uint64 `json:"sequence"`
}

func base(project string) string { return join("builds", hash(project)) }
func page(project string, n uint64) string {
	return join(base(project), "order", strconv.FormatUint(n, 10)+".json")
}
func body(project, v string) string { return join(base(project), "records", hash(v)+".json") }
func latest(project, branch string) string {
	return join(base(project), "latest", hash(branch)+".json")
}

func (s snapshot) policy(project string) (Policy, error) {
	var p Policy
	err := s.read(join(base(project), "policy.json"), &p)
	if os.IsNotExist(err) {
		if _, e := os.Stat(s.location(base(project))); os.IsNotExist(e) {
			return Policy{Project: project}, nil
		}
	}
	if err != nil {
		return p, err
	}
	if p.Project != project || p.Last == 0 || p.Strategy != "revision" && p.Strategy != "published" || p.Strategy == "revision" && p.Issuer == nil {
		return p, errors.New("invalid project policy")
	}
	return p, nil
}
func Context(dir Target, project string) (string, Policy, error) {
	if dir.External != nil {
		var result struct {
			StoreID        string
			LatestStrategy string
			Issuer         *record.Issuer
		}
		err := dir.call("build-context", params{"project": project}, &result)
		if err == nil && result.StoreID == "" {
			err = record.StoreMismatch
		}
		if err == nil && (result.LatestStrategy != "" && result.LatestStrategy != "revision" && result.LatestStrategy != "published" || result.LatestStrategy == "revision" && result.Issuer == nil || result.Issuer != nil && (!validIssuer(*result.Issuer, false) || result.LatestStrategy == "")) {
			err = record.Storage
		}
		return result.StoreID, Policy{Project: project, Strategy: result.LatestStrategy, Issuer: result.Issuer}, err
	}
	var id string
	var p Policy
	err := (root{dir, false}).access(true, true, func(s snapshot) error {
		id = s.meta.StoreID
		var err error
		p, err = s.policy(project)
		return err
	})
	return id, p, err
}

func (p Policy) Check(strategy string, numbered bool, issuer record.Issuer) error {
	if p.Strategy != "" {
		if strategy != "" && strategy != p.Strategy {
			return i18n.Errorf("%w: latest.strategy is %s", record.Conflict, p.Strategy)
		}
		strategy = p.Strategy
	}
	if strategy == "revision" && !numbered {
		return i18n.Errorf("%w: revision required", record.Conflict)
	}
	if numbered && p.Issuer != nil && *p.Issuer != issuer {
		return record.CounterMismatch
	}
	return nil
}

func (s snapshot) get(project, v string) (Entry, error) {
	var entry Entry
	entry.Record.SchemaVersion = 1 // Strict decode supports the original unversioned shape.
	err := s.read(body(project, v), &entry)
	if os.IsNotExist(err) {
		return entry, record.NotFound
	}
	if err != nil {
		return entry, err
	}
	r := entry.Record
	if r.Project != project || r.Version != v || entry.Sequence == 0 {
		return entry, errors.New("invalid stored record")
	}
	return entry, r.ValidateStored()
}

func Publish(dir Target, strategy, target string, w record.Work) error {
	if dir.External != nil {
		return externalPublish(dir, strategy, target, w)
	}
	r := root{dir, false}
	return r.access(true, false, func(s snapshot) error {
		if target == "" || target != s.meta.StoreID || w.Target != nil && target != *w.Target {
			return record.StoreMismatch
		}
		project, branch := w.Project, w.Git.Branch
		p, err := s.policy(project)
		if err != nil {
			return err
		}
		if err = p.Check(strategy, w.Revision != 0, w.Issuer); err != nil {
			return err
		}
		if prior, e := s.get(project, w.Version); e == nil {
			if prior.Record.SameContent(w.Record) {
				if dir.Preview && dir.Plan != nil {
					var x pointer
					if s.read(latest(project, branch), &x) != nil || x.Branch != branch || x.Project != project || x.Version == "" {
						return record.Recovery
					}
					*dir.Plan = Plan{"duplicate", x.Version, p.Strategy}
				}
				return nil
			}
			return prior.Record.ConflictWith(w.Record)
		} else if !errors.Is(e, record.NotFound) {
			return e
		}
		if p.Strategy == "" {
			p.Strategy = strategy
			if strategy == "" {
				p.Strategy = "published"
				if w.Revision > 0 {
					p.Strategy = "revision"
				}
			}
		}
		if w.Revision > 0 {
			p.Issuer = &w.Issuer
		}
		var old pointer
		e := s.read(latest(project, branch), &old)
		if e != nil && !os.IsNotExist(e) {
			return e
		}
		if e == nil && (old.Project != project || old.Branch != branch || old.Sequence == 0 || old.Sequence > p.Last || old.Version == "") {
			return errors.New("invalid latest pointer")
		}
		// A missing pointer is valid only for a previously unseen branch.
		if os.IsNotExist(e) && p.Last > 0 {
			for seq := p.Last; seq > 0; {
				var rows []Summary
				if err := s.read(page(project, (seq-1)/256), &rows); err != nil {
					return record.Recovery
				}
				if uint64(len(rows)) != (seq-1)%256+1 {
					return record.Recovery
				}
				for i := len(rows) - 1; i >= 0; i-- {
					if rows[i].Sequence != seq || rows[i].Branch == branch {
						return record.Recovery
					}
					seq--
				}
			}
		}
		revFile := join(base(project), "revisions", hash(branch), strconv.FormatUint(w.Revision, 10)+".json")
		if p.Strategy == "revision" {
			var previous pointer
			if e := s.read(revFile, &previous); e == nil {
				return i18n.Errorf("%w: revision %d already used on %s", record.Conflict, w.Revision, branch)
			} else if !os.IsNotExist(e) {
				return e
			}
		}
		if dir.Preview && dir.Plan != nil {
			candidate := old.Version
			if p.Strategy == "published" || old.Revision < w.Revision {
				candidate = w.Version
			}
			*dir.Plan = Plan{"new", candidate, p.Strategy}
		}
		now := time.Now().UTC()
		w.PublishedAt = &now
		p.Last++
		if p.Last == 0 {
			return errors.New("sequence overflow")
		}
		ref := pointer{project, branch, w.Version, w.Revision, p.Last}
		return r.commit(s, func(n snapshot) error {
			if err := n.write(body(project, w.Version), Entry{p.Last, w.Record}); err != nil {
				return err
			}
			if err := n.write(join(base(project), "policy.json"), p); err != nil {
				return err
			}
			if p.Strategy == "revision" {
				if err := n.write(revFile, ref); err != nil {
					return err
				}
			}
			if p.Strategy == "published" || old.Revision < w.Revision {
				if err := n.write(latest(project, branch), ref); err != nil {
					return err
				}
			}
			if p.Last == 1 {
				var names []string
				if err := s.read("names/projects.json", &names); err != nil && !os.IsNotExist(err) {
					return err
				}
				names = append(names, project)
				slices.Sort(names)
				if err := n.write("names/projects.json", names); err != nil {
					return err
				}
			}
			var rows []Summary
			path := page(project, (p.Last-1)/256)
			if (p.Last-1)%256 != 0 {
				if err := s.read(path, &rows); err != nil {
					return err
				}
			}
			if uint64(len(rows)) != (p.Last-1)%256 {
				return errors.New("order index inconsistent")
			}
			return n.write(path, append(rows, Summary{p.Last, w.Version, w.Revision, branch, now}))
		})
	})
}

func Get(dir Target, project, v string) (record.Record, error) {
	var entry Entry
	entry.Record.SchemaVersion = 1
	if dir.External != nil {
		e := dir.call("get", params{"project": project, "version": v}, &entry.Record)
		if e != nil {
			return entry.Record, e
		}
		if entry.Record.Project != project || entry.Record.Version != v {
			return entry.Record, record.Storage
		}
		return entry.Record, entry.Record.ValidateStored()
	}
	err := (root{dir, false}).access(false, false, func(s snapshot) error {
		var err error
		entry, err = s.get(project, v)
		return err
	})
	return entry.Record, err
}
func Latest(dir Target, project, branch string) (string, error) {
	var p pointer
	if dir.External != nil {
		e := dir.call("latest", params{"project": project, "branch": branch}, &p)
		if e == nil && (!version.Valid(p.Version) || p.Project != "" && p.Project != project || p.Branch != "" && p.Branch != branch) {
			return "", record.Storage
		}
		return p.Version, e
	}
	err := (root{dir, false}).access(false, false, func(s snapshot) error {
		err := s.read(latest(project, branch), &p)
		if os.IsNotExist(err) {
			return record.NotFound
		}
		if err != nil {
			return err
		}
		if p.Project != project || p.Branch != branch || p.Version == "" {
			return errors.New("invalid latest pointer")
		}
		if _, e := s.get(project, p.Version); e != nil {
			return record.Recovery
		}
		return nil
	})
	return p.Version, err
}
func List(dir Target, project, branch, before string, limit int) ([]Summary, error) {
	out := []Summary{}
	if dir.External != nil {
		e := dir.call("list", params{"project": project, "branch": branch, "before": before, "limit": limit}, &out)
		if e == nil {
			seen := map[string]bool{before: true}
			if limit > 0 && len(out) > limit {
				return nil, record.Storage
			}
			for _, x := range out {
				if !version.Valid(x.Version) || !version.Valid(x.Branch) || x.Sequence != 0 || seen[x.Version] || branch != "" && x.Branch != branch {
					return nil, record.Storage
				}
				seen[x.Version] = true
			}
		}
		return out, e
	}
	err := (root{dir, false}).access(false, false, func(s snapshot) error {
		p, err := s.policy(project)
		if err != nil {
			return err
		}
		seq := p.Last
		if before != "" {
			item, err := s.get(project, before)
			if err != nil {
				return err
			}
			if branch != "" && item.Record.Git.Branch != branch {
				return record.NotFound
			}
			seq = item.Sequence - 1
		}
		for seq > 0 && len(out) < limit {
			var rows []Summary
			if err := s.read(page(project, (seq-1)/256), &rows); err != nil {
				return err
			}
			for i := int((seq - 1) % 256); i >= 0 && len(out) < limit; i-- {
				if i >= len(rows) || rows[i].Sequence != seq {
					return errors.New("broken order index")
				}
				row := rows[i]
				seq--
				row.Sequence = 0
				if branch == "" || row.Branch == branch {
					if e := s.exists(body(project, row.Version)); e != nil {
						return e
					}
					out = append(out, row)
				}
			}
		}
		return nil
	})
	return out, err
}

package app

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/powerpower2005/gakinn/internal/config"
	"github.com/powerpower2005/gakinn/internal/fsutil"
	"github.com/powerpower2005/gakinn/internal/i18n"
	"github.com/powerpower2005/gakinn/internal/record"
	"github.com/powerpower2005/gakinn/internal/source"
	"github.com/powerpower2005/gakinn/internal/storage"
	"github.com/powerpower2005/gakinn/internal/version"
)

func baseline(c *config.Config, head string, warn io.Writer) (string, error) {
	if c.Base != "" {
		return c.Base, nil
	}
	if head == "" {
		git, err := source.Checkout()
		if err != nil {
			return "", err
		}
		head = git.Commit
	}
	base, err := source.NearestTag(head)
	if err != nil {
		return "", err
	}
	if base == "" {
		fmt.Fprintln(warn, c.Language.Text("warning: no reachable version tag, using 0.0.0"))
		base = "0.0.0"
	}
	return base, nil
}

func Bump(path, unit, from string, write, tag bool, warn io.Writer, lang i18n.Language) (string, error) {
	if tag && (write || from == "") {
		return "", fmt.Errorf("--tag requires --from and cannot use --write")
	}
	if write && from == "" {
		return "", fmt.Errorf("--write requires --from")
	}
	var result string
	run := func() error {
		c, err := config.Load(path, false)
		if err != nil {
			return err
		}
		if tag && c.Base == "" && unit != "auto" {
			expected, e := version.Bump(from, unit)
			if e == nil && source.HasTag(expected) {
				result = expected
				return nil
			}
		}
		c.SetLanguage(lang)
		base, err := baseline(c, "", warn)
		if err != nil {
			return err
		}
		start := from
		if start == "" {
			start = base
		}
		if unit == "auto" {
			unit, err = Auto(c, start)
			if err != nil {
				return err
			}
			if unit == "none" {
				result = base
				return nil
			}
		}
		result, err = version.Bump(start, unit)
		if err != nil {
			return err
		}
		if tag {
			if c.Base != "" || base != start && base != result {
				return i18n.Errorf("%w: --tag requires matching tag-based project", record.Conflict)
			}
			return source.Tag(result)
		}
		if !write {
			return nil
		}
		if base == result {
			return nil
		}
		if base != start {
			return i18n.Errorf("%w: base is %s, expected %s", record.Conflict, base, start)
		}
		return c.SetBase(result)
	}
	var err error
	if write {
		err = fsutil.Locked(path, true, run)
	} else {
		err = run()
	}
	return result, err
}

func Generate(c *config.Config, warn io.Writer) (string, error) {
	git, run, ci, err := source.Resolve(c.Source, c.PRBranch, c.RunEnv, c.SourcePlugin, true)
	if err != nil {
		return "", err
	}
	project := c.Project
	if project == "" {
		project = git.Repository
	}
	if !version.Name.MatchString(project) {
		return "", fmt.Errorf("set a valid project in .gakinn.yaml")
	}
	base, err := baseline(c, git.Commit, warn)
	if err != nil {
		return "", err
	}
	var preview uint64
	if c.Counter.Type != "" {
		preview = 1
		if config.InCI() && c.Counter.Type == "local" {
			fmt.Fprintln(warn, c.Language.Text("warning: a local counter requires one persistent build machine"))
		}
	}
	if _, err := version.Render(c.Format, base, git.Branch, git.Commit, preview); err != nil {
		return "", err
	}
	if c.Scope == "branch" && !strings.Contains(c.Format, ".BranchID") && !strings.Contains(c.Format, ".RawBranch") {
		fmt.Fprintln(warn, c.Language.Text("warning: use .BranchID to distinguish normalized branch names"))
	}
	var result string
	build := func() error {
		old, e := record.Read(c.Record)
		if e != nil && !os.IsNotExist(e) {
			return i18n.Errorf("refusing to overwrite invalid working file: %w", e)
		}
		w := record.Work{Run: run, Record: record.Record{
			CI: ci, SchemaVersion: 1, Project: project, Base: base, Git: git,
			CreatedAt: time.Now().UTC(), Artifacts: []record.Artifact{},
		}}
		if len(c.Outputs) > 0 {
			check := w
			check.Revision = preview
			// A retry renders the saved build, including previously appended artifacts.
			reuse := e == nil && run != "" && run == old.Run && git == old.Git && project == old.Project && base == old.Base && old.Type == c.Counter.Type
			if reuse {
				check.Revision = old.Revision
			}
			check.Version, err = version.Render(c.Format, base, git.Branch, git.Commit, check.Revision)
			if reuse && check.Version == old.Version {
				check = old
			}
			if err != nil {
				return err
			}
			dry := *c
			dry.Preview = true
			if err = Render(&dry, check); err != nil {
				return err
			}
		}
		var policy storage.Policy
		if c.Store.Type != "" {
			id, p, err := storage.Context(c.Store, project)
			if err != nil && !(c.Preview && os.IsNotExist(err)) && !(c.Preview && errors.Is(err, record.NotFound)) {
				return err
			}
			w.Target = &id
			policy = p
		}
		issuer := record.Issuer{Type: c.Counter.Type, Scope: c.Scope}
		if policy.Issuer != nil {
			issuer.ID = policy.Issuer.ID
		}
		if err := policy.Check(c.Strategy, c.Counter.Type != "", issuer); err != nil {
			return err
		}
		if c.Counter.Type == "local" && c.Store.Type == "git" && !c.Single {
			if c.Strategy != "published" && policy.Strategy != "published" {
				return fmt.Errorf("local counter with Git Store requires single-writer")
			}
			fmt.Fprintln(warn, c.Language.Text("warning: local numbers may overlap on other machines"))
		}
		if c.Counter.Type != "" {
			var err error
			w.Issuer, w.Revision, err = storage.Allocate(c.Counter, project, c.Scope, git.Branch, run, issuer.ID)
			if err != nil {
				return err
			}
		}
		if c.Preview && c.Counter.External != nil && w.Revision == 0 {
			result = c.Language.Text("<pending>")
			return nil
		}
		v, err := version.Render(c.Format, base, git.Branch, git.Commit, w.Revision)
		if err != nil {
			return err
		}
		result = v
		w.Version = v
		if e == nil && w.SameBuild(old) {
			return Render(c, old)
		}
		return renderFiles(c, w, true)
	}
	if c.Preview {
		err = build()
		result = c.Language.Text("preview (unconfirmed): ") + result
	} else {
		err = fsutil.Locked(c.Record, true, build)
	}
	return result, err
}

func Append(c *config.Config, a record.Artifact, inputs []string) error {
	return fsutil.Locked(c.Record, true, func() error {
		work, err := record.Read(c.Record)
		if err != nil {
			return err
		}
		if len(inputs) == 0 {
			if err = work.Add(a, false); err != nil {
				return err
			}
		} else {
			for _, path := range inputs {
				other, err := record.Read(path)
				if err != nil {
					return err
				}
				if !work.SameBuild(other) {
					return i18n.Errorf("%w: %s belongs to another build", record.Conflict, path)
				}
				for _, item := range other.Artifacts {
					if err = work.Add(item, true); err != nil {
						return err
					}
				}
			}
		}
		return fsutil.WriteJSON(c.Record, work)
	})
}

func Publish(c *config.Config, expected string) (string, error) {
	target := c.Store
	var plan storage.Plan
	if c.Preview {
		target.Plan = &plan
	}
	var result string
	publish := func() error {
		w, err := record.Read(c.Record)
		if err != nil {
			return err
		}
		if c.Project != "" && c.Project != w.Project {
			return i18n.Errorf("%w: project mismatch", record.Conflict)
		}
		if w.Target != nil {
			if expected != "" && expected != *w.Target {
				return record.StoreMismatch
			}
			expected = *w.Target
		}
		if expected == "" {
			return fmt.Errorf("unbound working file: confirm with --target-store-id")
		}
		result = w.Version
		strategy := c.Strategy
		if c.Store.Type == "git" && w.Type == "local" && !c.Single {
			if strategy == "" {
				_, p, e := storage.Context(c.Store, w.Project)
				if e != nil {
					return e
				}
				strategy = p.Strategy
			}
			if strategy != "published" {
				return fmt.Errorf("local counter with Git Store requires single-writer")
			}
		}
		return storage.Publish(target, strategy, expected, w)
	}
	var err error
	if c.Preview {
		err = publish()
		result = c.Language.Text("preview: ") + result + " " + plan.Describe(c.Language)
	} else {
		err = fsutil.Locked(c.Record, true, publish)
	}
	return result, err
}

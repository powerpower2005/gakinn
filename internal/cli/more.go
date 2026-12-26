package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/powerpower2005/gakinn/internal/app"
	"github.com/powerpower2005/gakinn/internal/config"
	"github.com/powerpower2005/gakinn/internal/i18n"
	"github.com/powerpower2005/gakinn/internal/plugin"
	"github.com/powerpower2005/gakinn/internal/record"
	"github.com/powerpower2005/gakinn/internal/storage"
	"github.com/powerpower2005/gakinn/internal/verify"
	"github.com/powerpower2005/gakinn/internal/version"
	"go.yaml.in/yaml/v3"
)

func (cmd *command) init(path string, args []string) error {
	f := flags("init")
	name := f.String("project", filepath.Base(filepath.Dir(path)), "")
	counter := f.String("counter", "local", "")
	store := f.String("store", "file", "")
	strategy := f.String("strategy", "", "")
	format := f.String("format", version.DefaultFormat, "")
	base := f.String("base", "0.1.0", "")
	remote := f.String("remote", "origin", "")
	if e := f.Parse(args); e != nil {
		return e
	}
	if f.NArg() != 0 || !version.Name.MatchString(*name) || *store != "file" && *store != "git" && *store != "none" || *counter != "git" && *counter != "local" && *counter != "none" {
		return errors.New("invalid project, store or counter")
	}
	if _, e := version.Parse(*base); e != nil {
		return e
	}
	n := uint64(1)
	if *counter == "none" {
		n = 0
	}
	if _, e := version.Render(*format, *base, "main", strings.Repeat("a", 40), n); e != nil {
		return e
	}
	if *strategy == "" {
		*strategy = "revision"
		if n == 0 {
			*strategy = "published"
		}
	}
	if *strategy != "published" && (*strategy != "revision" || n == 0 || *store == "git" && *counter == "local") {
		return errors.New("invalid counter/strategy combination")
	}
	target := func(t string) map[string]string {
		v := map[string]string{"type": t}
		if t == "git" {
			v["remote"] = *remote
		}
		return v
	}
	doc := map[string]any{"project": *name, "format": *format, "base": *base, "counter": target(*counter)}
	if *store != "none" {
		doc["store"] = target(*store)
		doc["latest"] = map[string]string{"strategy": *strategy}
	}
	b, e := yaml.Marshal(doc)
	if e != nil {
		return e
	}
	file, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	_, e = file.Write(b)
	ce := file.Close()
	if e != nil {
		return e
	}
	if ce != nil {
		return ce
	}
	fmt.Fprintln(cmd.out, path)
	return nil
}
func (cmd *command) more(c *config.Config, name string, args []string) error {
	f := flags(name)
	var asJSON bool
	js := func() { f.BoolVar(&asJSON, "json", false, "") }
	encode := func(x any) error { return json.NewEncoder(cmd.out).Encode(x) }
	line := func(s string, e error) error {
		if e == nil {
			fmt.Fprintln(cmd.out, s)
		}
		return e
	}
	parse := func(n int) error {
		if e := f.Parse(args); e != nil {
			return e
		}
		if f.NArg() != n {
			return i18n.Errorf("%s requires %d positional argument(s)", name, n)
		}
		if c.Preview {
			c.DryRun()
		}
		return nil
	}
	switch name {
	case "doctor", "plugin check":
		if e := parse(0); e != nil {
			return e
		}
		return cmd.diagnose(c, name == "plugin check")
	case "render", "inspect":
		var field string
		if name == "inspect" {
			js()
			f.StringVar(&field, "field", "", "")
		}
		if e := parse(0); e != nil {
			return e
		}
		w, e := record.Read(c.Record)
		if e != nil {
			return e
		}
		if name == "render" {
			return app.Render(c, w)
		}
		if asJSON && field != "" {
			return errors.New("choose --field or --json")
		}
		if asJSON {
			return encode(w)
		}
		if field != "" {
			b, _ := json.Marshal(w)
			d := json.NewDecoder(bytes.NewReader(b))
			d.UseNumber()
			var x any
			if e = d.Decode(&x); e != nil {
				return e
			}
			for _, key := range strings.Split(field, ".") {
				m, _ := x.(map[string]any)
				x = m[key]
			}
			switch x.(type) {
			case string, json.Number, bool:
				return line(fmt.Sprint(x), nil)
			}
			return errors.New("missing or non-scalar field")
		}
		fmt.Fprintf(cmd.out, cmd.lang.Text("%s %s revision=%d commit=%s artifacts=%d\n"), w.Project, w.Version, w.Revision, w.Git.Commit, len(w.Artifacts))
		return nil
	case "projects", "products":
		js()
		limit := f.Int("limit", 0, "")
		after := f.String("after", "", "")
		if e := parse(0); e != nil {
			return e
		}
		if *limit < 0 {
			return errors.New("invalid limit")
		}
		rows, e := storage.Names(c.Store, name, *after, *limit)
		if e != nil {
			return e
		}
		if asJSON {
			return encode(rows)
		}
		for _, x := range rows {
			fmt.Fprintln(cmd.out, x.Name)
		}
		return nil
	case "product compose", "product publish":
		file := f.String("f", "", "")
		f.BoolVar(&c.Preview, "dry-run", false, "")
		var out, sha string
		if name == "product compose" {
			f.StringVar(&out, "o", "", "")
		} else {
			f.StringVar(&sha, "expected-sha256", "", "")
		}
		if e := parse(0); e != nil {
			return e
		}
		if *file == "" {
			return errors.New("-f required")
		}
		if name == "product compose" {
			return line(app.Compose(c, *file, out))
		}
		return line(app.PublishProduct(c, *file, sha))
	case "product get", "product latest", "product list", "product diff":
		js()
		product := f.String("product", "", "")
		n := 0
		limit := 20
		var before string
		switch name {
		case "product get":
			n = 1
		case "product diff":
			n = 2
		case "product list":
			f.IntVar(&limit, "limit", 20, "")
			f.StringVar(&before, "before", "", "")
		}
		if e := parse(n); e != nil {
			return e
		}
		if !version.Name.MatchString(*product) || limit < 1 {
			return errors.New("valid --product and positive --limit required")
		}
		switch name {
		case "product latest":
			v, e := storage.LatestProduct(c.Store, *product)
			if e != nil {
				return e
			}
			if asJSON {
				return encode(map[string]string{"version": v})
			}
			return line(v, nil)
		case "product list":
			rows, e := storage.ListProducts(c.Store, *product, before, limit)
			if e != nil {
				return e
			}
			if asJSON {
				return encode(rows)
			}
			fmt.Fprintln(cmd.out, cmd.lang.Text("VERSION\tREVISION\tCOMPONENTS\tPUBLISHED"))
			for _, r := range rows {
				fmt.Fprintf(cmd.out, "%s\t%d\t%d\t%s\n", r.Version, r.Revision, r.Count, r.Published)
			}
			return nil
		}
		a, e := storage.GetProduct(c.Store, *product, f.Arg(0))
		if e != nil {
			return e
		}
		if name == "product get" {
			return encode(a)
		}
		b, e := storage.GetProduct(c.Store, *product, f.Arg(1))
		if e != nil {
			return e
		}
		rows := record.Diff(a, b)
		if asJSON {
			return encode(rows)
		}
		for _, r := range rows {
			fmt.Fprintln(cmd.out, r.Name, cmd.lang.Text(r.Status), strings.Join(r.Fields, ","))
		}
		return nil
	case "verify", "product verify", "export":
		v := f.String("version", "", "")
		var project, product, mode, target string
		if name != "product verify" {
			f.StringVar(&project, "project", "", "")
		}
		if name != "verify" {
			f.StringVar(&product, "product", "", "")
		}
		if name == "export" {
			f.StringVar(&target, "target", "", "")
		} else {
			js()
			f.StringVar(&mode, "mode", "auto", "")
		}
		if e := parse(0); e != nil {
			return e
		}
		if name == "verify" && project == "" {
			project = c.Project
		}
		if (project == "") == (product == "") || !version.Valid(*v) || !version.Name.MatchString(project+product) {
			return errors.New("specify one --project or --product and --version")
		}
		var b *record.Record
		var p *record.Product
		var data any
		kind := "build"
		if product != "" {
			x, e := storage.GetProduct(c.Store, product, *v)
			if e != nil {
				return e
			}
			p = &x
			data = p
			kind = "product"
		} else {
			x, e := storage.Get(c.Store, project, *v)
			if e != nil {
				return e
			}
			b = &x
			data = b
		}
		if name == "export" {
			s, ok := c.Exporters[target]
			if !ok {
				return errors.New("unknown exporter target")
			}
			var result struct{ Output string }
			e := s.Call("export", kind, "", map[string]any{"kind": kind, "record": data}, &result)
			if errors.Is(e, plugin.Conflict) {
				return record.Conflict
			}
			if e != nil {
				return e
			}
			if result.Output == "" {
				return errors.New("empty export")
			}
			_, e = fmt.Fprint(cmd.out, result.Output)
			return e
		}
		if mode != "access" && mode != "auto" && mode != "integrity" {
			return errors.New("invalid verify mode")
		}
		report := verify.Run(verify.Client(), mode, b, p)
		if !report.Available {
			cmd.exit = 2
		}
		if asJSON {
			return encode(report)
		}
		fmt.Fprintln(cmd.out, cmd.lang.Text("COMPONENT\tARTIFACT\tPLATFORM\tSTATUS\tMETHOD\tINTEGRITY"))
		groups := report.Components
		if report.Items != nil {
			groups = []verify.Component{{Name: project, Items: *report.Items}}
		}
		for _, g := range groups {
			for _, a := range g.Items {
				fmt.Fprintf(cmd.out, "%s\t%s\t%s\t%s\t%s\t%s\n", g.Name, a.Name, a.Platform, cmd.lang.Text(a.Status), cmd.lang.Text(a.Method), cmd.lang.Text(a.Integrity))
			}
		}
		return nil
	}
	return i18n.Errorf("unknown command %q, see gakinn --help", name)
}
func (cmd *command) diagnose(c *config.Config, onlyPlugins bool) error {
	var failures []error
	check := func(label string, e error) {
		label = cmd.lang.Text(label)
		if e != nil {
			failures = append(failures, i18n.Errorf("%s: %w", label, e))
			return
		}
		fmt.Fprintln(cmd.out, label, cmd.lang.Text("ok"))
	}
	if !onlyPlugins {
		c.DryRun()
		_, e := app.Generate(c, cmd.warn)
		check("source and configuration", e)
		if c.Bump == "branch" {
			_, err := app.Auto(c, c.Base)
			check("branch bump policy", err)
		}
		for k, t := range map[string]storage.Target{"store": c.Store, "counter": c.Counter} {
			if t.Type == "" {
				fmt.Fprintln(cmd.out, cmd.lang.Text(k), cmd.lang.Text("n/a"))
				continue
			}
			if t.External != nil {
				continue
			}
			_, e := storage.Info(t, k == "counter", false)
			if errors.Is(e, record.NotFound) {
				fmt.Fprintln(cmd.out, cmd.lang.Text(k), cmd.lang.Text("not initialized"))
				continue
			}
			check(k, e)
		}
		fmt.Fprintln(cmd.out, cmd.lang.Text("write permission unverified"))
	}
	plugins := []*plugin.Spec{c.SourcePlugin, c.BumpPlugin, c.Counter.External, c.Store.External}
	for _, s := range c.Exporters {
		plugins = append(plugins, &s)
	}
	count := 0
	for _, s := range plugins {
		if s != nil {
			count++
			if onlyPlugins {
				check(s.Kind+"-"+s.Type, checkPlugin(c, *s))
			} else {
				_, e := s.Info()
				check(s.Kind+"-"+s.Type, e)
			}
		}
	}
	if onlyPlugins && count == 0 {
		return errors.New("no external plugins configured")
	}
	if len(failures) > 0 {
		cmd.exit = 1
		for _, e := range failures {
			fmt.Fprintln(cmd.out, cmd.lang.Text("failed"), cmd.lang.Message(e))
		}
	}
	return nil
}

package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"strconv"
	"strings"
	"text/template"

	"github.com/powerpower2005/gakinn/internal/config"
	"github.com/powerpower2005/gakinn/internal/fsutil"
	"github.com/powerpower2005/gakinn/internal/i18n"
	"github.com/powerpower2005/gakinn/internal/record"
	"github.com/powerpower2005/gakinn/internal/source"
	"github.com/powerpower2005/gakinn/internal/version"
)

func Render(c *config.Config, w record.Work) error {
	return renderFiles(c, w, false)
}
func renderFiles(c *config.Config, w record.Work, includeWork bool) error {
	results := map[string][]byte{}
	for _, output := range c.Outputs {
		protected := []string{}
		for _, item := range c.Outputs {
			protected = append(protected, item.Template)
		}
		for p := range results {
			protected = append(protected, p)
		}
		if err := c.CheckOutput(output.Path, protected...); err != nil {
			return err
		}
		b, e := os.ReadFile(output.Template)
		if e != nil {
			return e
		}
		t, e := template.New("output").Option("missingkey=error").Funcs(template.FuncMap{"trunc": func(n int, x string) string { v := []rune(x); return string(v[:max(0, min(n, len(v)))]) }, "quote": func(x any) string { return strconv.Quote(fmt.Sprint(x)) }, "lower": strings.ToLower, "upper": strings.ToUpper}).Parse(string(b))
		if e != nil {
			return e
		}
		var buf bytes.Buffer
		data := map[string]any{"Version": w.Version, "Project": w.Project, "Git": w.Git, "Artifacts": w.Artifacts, "Repository": w.Git.Repository, "Revision": w.Revision, "CI": w.CI, "CreatedAt": w.CreatedAt}
		for _, key := range []string{"Base", "Major", "Minor", "Patch", "Branch", "RawBranch", "BranchID", "Commit", "FullCommit"} {
			value, err := version.Render("{{."+key+"}}", w.Base, w.Git.Branch, w.Git.Commit, w.Revision)
			if err != nil {
				return err
			}
			data[key] = value
		}
		if e = t.Execute(&buf, data); e != nil {
			return e
		}
		if _, dup := results[output.Path]; dup {
			return i18n.Errorf("duplicate output %s", output.Path)
		}
		results[output.Path] = buf.Bytes()
	}
	if c.Preview {
		return nil
	}
	if includeWork {
		if len(results) == 0 {
			return fsutil.WriteJSON(c.Record, w)
		}
		raw, e := json.MarshalIndent(w, "", "  ")
		if e != nil {
			return e
		}
		results[c.Record] = append(raw, '\n')
	}
	return fsutil.WriteBatch(results, c.Record)
}
func Auto(c *config.Config, from string) (string, error) {
	if c.Bump == "" {
		return "", fmt.Errorf("configure bump policy")
	}
	g, _, _, e := source.Resolve(c.Source, c.PRBranch, c.RunEnv, c.SourcePlugin, true)
	if e != nil {
		return "", e
	}
	unit := "none"
	if c.BumpPlugin != nil {
		start, msgs, e := source.Messages(from)
		if e != nil {
			return "", e
		}
		var result struct{ Increment string }
		if e = c.BumpPlugin.Call("decide", "", "", map[string]any{"base": from, "branch": g.Branch, "fromCommit": start, "toCommit": g.Commit, "messages": msgs}, &result); e != nil {
			return "", e
		}
		unit = result.Increment
	} else {
		matched := false
		for _, r := range c.Rules {
			ok, e := path.Match(r.Branch, g.Branch)
			if e != nil {
				return "", e
			}
			if ok {
				if matched {
					return "", fmt.Errorf("ambiguous branch bump policy")
				}
				matched = true
				unit = r.Increment
			}
		}
	}
	switch unit {
	case "major", "minor", "patch", "none":
		return unit, nil
	}
	return "", fmt.Errorf("invalid increment")
}

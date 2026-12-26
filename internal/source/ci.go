package source

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/powerpower2005/gakinn/internal/i18n"
	"github.com/powerpower2005/gakinn/internal/plugin"
	"github.com/powerpower2005/gakinn/internal/version"
)

type CI struct {
	Provider string `json:"provider"`
	RunID    string `json:"runId,omitempty"`
	Attempt  uint64 `json:"attempt,omitempty"`
	URL      string `json:"url,omitempty"`
}

var providers = []string{"github-actions", "jenkins", "azure-pipelines", "teamcity"}

func Builtin(s string) bool { return s == "auto" || s == "local" || slices.Contains(providers, s) }
func Detect() []string {
	var out []string
	for i, k := range []string{"GITHUB_ACTIONS", "JENKINS_URL", "TF_BUILD", "TEAMCITY_VERSION"} {
		if v := os.Getenv(k); v != "" && !strings.EqualFold(v, "false") {
			out = append(out, providers[i])
		}
	}
	return out
}
func (c *CI) Valid() bool {
	if c == nil {
		return true
	}
	if !version.Valid(c.Provider) || c.RunID != "" && !version.Valid(c.RunID) {
		return false
	}
	if c.URL == "" {
		return true
	}
	u, e := url.Parse(c.URL)
	return e == nil && u.User == nil && u.RawQuery == "" && u.Fragment == "" && u.Host != "" && (u.Scheme == "https" || u.Scheme == "http")
}
func Resolve(kind, pr, env string, external *plugin.Spec, needGit bool) (Git, string, *CI, error) {
	var g Git
	var run string
	var c *CI
	var e error
	if needGit {
		g, e = Checkout()
		if e != nil {
			return g, "", nil, e
		}
	}
	if kind == "auto" {
		d := Detect()
		if len(d) > 1 {
			return g, "", nil, i18n.Errorf("select source explicitly: %v", d)
		}
		kind = "local"
		if len(d) > 0 {
			kind = d[0]
		}
	}
	get := os.Getenv
	if external != nil {
		var result struct {
			Git
			Run string
			CI  *CI
		}
		if e = external.Call("resolve", "", "", struct{}{}, &result); e != nil {
			return g, "", nil, e
		}
		if !version.Valid(result.Branch) || !version.Valid(result.Repository) || !regexp.MustCompile("^([0-9a-f]{40}|[0-9a-f]{64})$").MatchString(result.Commit) || needGit && result.Commit != g.Commit {
			return g, "", nil, fmt.Errorf("source does not match checkout")
		}
		g = result.Git
		run = result.Run
		c = result.CI
	} else if kind != "local" {
		var fields []string
		var branch, attempt string
		c = &CI{Provider: kind}
		switch kind {
		case "github-actions":
			c.RunID = get("GITHUB_RUN_ID")
			attempt = get("GITHUB_RUN_ATTEMPT")
			fields = []string{get("GITHUB_REPOSITORY_ID"), c.RunID, attempt}
			server := strings.TrimSuffix(get("GITHUB_SERVER_URL"), "/")
			if server == "" {
				server = "https://github.com"
			}
			if server != "https://github.com" {
				fields = append([]string{server}, fields...)
			}
			if repo := get("GITHUB_REPOSITORY"); repo != "" {
				g.Repository = filepath.Base(repo)
				if c.RunID != "" {
					c.URL = server + "/" + repo + "/actions/runs/" + url.PathEscape(c.RunID)
				}
			}
			branch = get("GITHUB_REF_NAME")
			if get("GITHUB_HEAD_REF") != "" {
				branch = get("GITHUB_HEAD_REF")
				if pr == "base" {
					branch = get("GITHUB_BASE_REF")
				}
			}
		case "jenkins":
			fields = []string{get("JENKINS_URL"), get("JOB_NAME"), get("BUILD_TAG")}
			c.RunID = get("BUILD_NUMBER")
			c.URL = get("BUILD_URL")
			branch = get("BRANCH_NAME")
		case "azure-pipelines":
			c.RunID = get("BUILD_BUILDID")
			attempt = get("SYSTEM_JOBATTEMPT")
			fields = []string{get("SYSTEM_COLLECTIONURI"), get("SYSTEM_TEAMPROJECTID"), c.RunID, attempt}
			branch = strings.TrimPrefix(get("BUILD_SOURCEBRANCH"), "refs/heads/")
		case "teamcity":
			c.RunID = get("BUILD_NUMBER")
			fields = []string{get("TEAMCITY_SERVER_URL"), get("TEAMCITY_BUILDCONF_NAME"), c.RunID}
			branch = get("TEAMCITY_BUILD_BRANCH")
		}
		if branch != "" {
			g.Branch = branch
		}
		if attempt != "" {
			c.Attempt, e = strconv.ParseUint(attempt, 10, 64)
			if e != nil || c.Attempt == 0 {
				return g, "", nil, fmt.Errorf("invalid CI attempt")
			}
		}
		if env == "" {
			run = kind
			for _, v := range fields {
				if !version.Valid(v) {
					return g, "", nil, i18n.Errorf("%s: missing execution identity, set run-id-env", kind)
				}
				run += "/" + url.PathEscape(v)
			}
		}
	}
	if env != "" {
		run = get(env)
	}
	if (env != "" || kind != "local") && !version.Valid(run) || needGit && !version.Valid(g.Branch) || !c.Valid() {
		return g, "", nil, i18n.Errorf("invalid source or missing execution ID in %s", env)
	}
	return g, run, c, nil
}
func HasTag(base string) bool {
	head, err := git("rev-parse", "HEAD")
	if err != nil {
		return false
	}
	existing, e := git("rev-parse", "--verify", "refs/tags/v"+base+"^{commit}")
	return e == nil && head == existing
}
func Tag(base string) error {
	head, e := git("rev-parse", "HEAD")
	if e != nil {
		return e
	}
	ref := "v" + base
	if prev, e := git("rev-parse", "--verify", "refs/tags/"+ref+"^{commit}"); e == nil {
		if prev == head {
			return nil
		}
		return i18n.Errorf("tag %s points to another commit", ref)
	}
	_, e = git("tag", ref, head)
	return e
}
func Messages(base string) (string, []string, error) {
	if shallow, e := git("rev-parse", "--is-shallow-repository"); e != nil || shallow != "false" {
		return "", nil, fmt.Errorf("full history required")
	}
	var from string
	for _, prefix := range []string{"", "v"} {
		id, e := git("rev-parse", "--verify", "refs/tags/"+prefix+base+"^{commit}")
		if e != nil {
			continue
		}
		if from != "" && from != id {
			return "", nil, fmt.Errorf("ambiguous base tag")
		}
		from = id
	}
	if from == "" {
		return "", nil, fmt.Errorf("base tag not found")
	}
	if _, e := git("merge-base", "--is-ancestor", from, "HEAD"); e != nil {
		return "", nil, e
	}
	s, e := git("log", "--format=%B%x00", from+"..HEAD")
	return from, strings.Split(strings.TrimSuffix(s, "\x00"), "\x00"), e
}

package cli

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestProductFlow(t *testing.T) {
	fixture(t)
	save(t, ".gakinn.yaml", configText+"productPolicies:\n  suite:\n    requiredComponents:\n    - api\n    - {name: worker, project: client, artifacts: [{name: client, platform: linux}]}\n")
	run(t, "generate", "--dry-run")
	for _, p := range []string{".gakinn", "version.json", "version.json.gakinn.lock"} {
		if _, e := os.Stat(p); !os.IsNotExist(e) {
			t.Fatal(p, e)
		}
	}
	v := run(t, "generate")
	save(t, "data", "hello")
	run(t, "append", "--name", "client", "--type", "archive", "--platform", "linux", "--uri", "file://test", "--file", "data")
	if run(t, "inspect", "--field", "git.commit") != git(t, "rev-parse", "HEAD") {
		t.Fatal("inspect")
	}
	run(t, "publish", "--dry-run")
	if run(t, "projects", "--json") != "[]" {
		t.Fatal("dry run wrote")
	}
	run(t, "publish")
	save(t, "api.yaml", strings.Replace(configText, "project: client", "project: api", 1))
	a := run(t, "--config", "api.yaml", "generate")
	run(t, "--config", "api.yaml", "append", "--name", "server", "--type", "oci", "--platform", "linux", "--uri", "registry.example.org/org/image@sha256:"+strings.Repeat("a", 64))
	run(t, "--config", "api.yaml", "publish")
	recipe := fmt.Sprintf("product: suite\nversion: '1.0.0'\ncomponents:\n- {name: worker, project: client, version: '%s', artifacts: [{name: client, platform: linux}]}\n- {name: api, project: api, version: '%s', artifacts: [{name: server, platform: linux}]}\n", v, a)
	save(t, "input.yaml", recipe)
	compose := []string{"product", "compose", "-f", "input.yaml", "-o", "lock.json"}
	run(t, append(compose, "--dry-run")...)
	if _, e := os.Stat("lock.json"); !os.IsNotExist(e) {
		t.Fatal(e)
	}
	sha := run(t, compose...)
	if len(sha) != 64 || run(t, compose...) != sha {
		t.Fatal("not reused")
	}
	save(t, "input.yaml", strings.Replace(recipe, "name: api", "name: another", 1))
	fail(t, "missing required", compose...)
	publish := []string{"product", "publish", "-f", "lock.json", "--expected-sha256"}
	fail(t, "CONFLICT", append(publish, strings.Repeat("0", 64))...)
	run(t, append(publish, sha, "--dry-run")...)
	if run(t, "products", "--json") != "[]" {
		t.Fatal("dry run wrote")
	}
	run(t, append(publish, sha)...)
	run(t, append(publish, sha)...)
	if run(t, "product", "latest", "--product", "suite") != "1.0.0" {
		t.Fatal("latest")
	}
	got := run(t, "product", "get", "--product", "suite", "1.0.0")
	if strings.Contains(got, "counterId") || strings.Contains(got, "sourceStoreId") || !strings.Contains(got, "sha256:2cf24") {
		t.Fatal(got)
	}
	save(t, "input.yaml", strings.Replace(recipe, "1.0.0", "1.0.1", 1))
	run(t, append(publish, run(t, compose...))...)
	rows := run(t, "product", "list", "--product", "suite", "--json", "--before", "1.0.1")
	if !strings.Contains(rows, "1.0.0") || strings.Contains(rows, "1.0.1") {
		t.Fatal(rows)
	}
	diff := run(t, "product", "diff", "--product", "suite", "--json", "1.0.0", "1.0.1")
	if strings.Count(diff, "unchanged") != 2 {
		t.Fatal(diff)
	}
	var out, errs bytes.Buffer
	if Run([]string{"verify", "--version", v, "--json"}, &out, &errs) != 2 || !strings.Contains(out.String(), "unsupported") || errs.Len() != 0 {
		t.Fatal(out.String(), errs.String())
	}
}
func TestBumpAutoAndRender(t *testing.T) {
	fixture(t)
	t.Setenv("BUILD_KEY", "run-1")
	save(t, ".gakinn.yaml", configText+"bump: {type: branch, rules: [{branch: main, increment: minor}]}\noutputs: [{template: header.tmpl, path: version.h}]\n")
	save(t, "header.tmpl", "{{.Version | quote}}")
	for range 2 {
		if got := run(t, "bump", "auto", "--from", "1.2.3", "--write"); got != "1.3.0" {
			t.Fatal(got)
		}
	}
	v := run(t, "generate")
	if read(t, "version.h") != "\""+v+"\"" {
		t.Fatal("render")
	}
	fail(t, "exists", "init")
}
func TestLocalTag(t *testing.T) {
	fixture(t)
	save(t, ".gakinn.yaml", "source: local\n")
	git(t, "tag", "v1.2.3")
	git(t, "-c", "user.name=Test", "-c", "user.email=test@example.org", "-c", "commit.gpgsign=false", "commit", "--allow-empty", "-m", "new")
	for range 2 {
		if run(t, "bump", "patch", "--from", "1.2.3", "--tag") != "1.2.4" {
			t.Fatal("tag retry")
		}
	}
	if git(t, "rev-parse", "HEAD") != git(t, "rev-parse", "v1.2.4") {
		t.Fatal("tag mismatch")
	}
}

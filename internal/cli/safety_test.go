package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPreflightAndTemplateFailure(t *testing.T) {
	fixture(t)
	save(t, ".gakinn.yaml", configText+"recovery: {path: independent}\n")
	run(t, "generate")
	old := read(t, "version.json")
	save(t, ".gakinn.yaml", configText)
	fail(t, "RECOVERY_REQUIRED", "generate", "--dry-run")
	var out, err bytes.Buffer
	if Run([]string{"doctor"}, &out, &err) == 0 || !strings.Contains(out.String(), "RECOVERY_REQUIRED") {
		t.Fatal(out.String(), err.String())
	}
	save(t, ".gakinn.yaml", configText+"recovery: {path: independent}\noutputs: [{template: missing.tmpl, path: header.h}]\n")
	t.Setenv("BUILD_KEY", "next")
	fail(t, "missing.tmpl", "generate")
	if read(t, "version.json") != old {
		t.Fatal("failed generate replaced work")
	}
	save(t, "missing.tmpl", "{{.Revision}}")
	run(t, "generate")
	if read(t, "header.h") != "2" {
		t.Fatal("failed generation consumed number")
	}
}
func TestLockDestinations(t *testing.T) {
	fixture(t)
	v := run(t, "generate")
	appendFile(t, "linux", "https://example.org/a")
	run(t, "publish")
	save(t, "product.yaml", "product: demo\nversion: 'v1'\nrevision: 1\ncomponents:\n- {name: api, project: client, version: '"+v+"', artifacts: [{name: client, platform: linux}]}\n")
	args := []string{"product", "compose", "-f", "product.yaml", "-o"}
	paths := []string{".gakinn/store/CURRENT", ".gakinn/counter/foo", "version.json", "product.yaml"}
	if os.Symlink(".gakinn/store", "alias") == nil {
		paths = append(paths, "alias/CURRENT")
	}
	for _, path := range paths {
		fail(t, "unsafe output", append(args, path)...)
		fail(t, "unsafe output", append(args, path, "--dry-run")...)
	}
	run(t, append(args, "lock.json")...)
	bad := strings.Replace(read(t, "lock.json"), `"schemaVersion": 1`, `"schemaVersion": 99`, 1)
	save(t, "lock.json", bad)
	fail(t, "UNSUPPORTED_FORMAT", append(args, "lock.json")...)
	if read(t, "lock.json") != bad {
		t.Fatal("unsupported bytes changed")
	}
}
func TestPublishPreview(t *testing.T) {
	fixture(t)
	v := run(t, "generate")
	for _, status := range []string{"new", "duplicate"} {
		out := run(t, "publish", "--dry-run")
		if !strings.Contains(out, "status="+status) || !strings.Contains(out, "latest="+v) {
			t.Fatal(out)
		}
		run(t, "publish")
	}
}

func TestGuardLocalGitAlias(t *testing.T) {
	fixture(t)
	remote := filepath.Join(t.TempDir(), "data.git")
	git(t, "init", "--bare", remote)
	git(t, "remote", "add", "archive", remote)
	save(t, ".gakinn.yaml", "project: client\nbase: 1.2.3\nstore: {type: git, remote: archive}\ncounter: {type: git, remote: archive}\n")
	run(t, "store", "init")
	ref := filepath.Join(remote, "refs", "gakinn", "data")
	before := read(t, ref)
	save(t, "out.tmpl", "{{.Version}}")
	save(t, ".gakinn.yaml", read(t, ".gakinn.yaml")+"outputs: [{template: out.tmpl, path: '"+filepath.ToSlash(ref)+"'}]\n")
	fail(t, "unsafe output", "generate", "--dry-run")
	fail(t, "unsafe output", "generate")
	if read(t, ref) != before {
		t.Fatal("git ref modified")
	}
}
func TestReuseArtifactsInTemplate(t *testing.T) {
	fixture(t)
	id := run(t, "generate")
	appendFile(t, "linux", "https://example.org/a")
	save(t, "out.tmpl", "{{ (index .Artifacts 0).URI }}")
	save(t, ".gakinn.yaml", configText+"outputs: [{template: out.tmpl, path: file.txt}]\n")
	if run(t, "generate") != id || read(t, "file.txt") != "https://example.org/a" {
		t.Fatal("wrong retry")
	}
}
func TestDoctorRules(t *testing.T) {
	fixture(t)
	for _, rules := range []string{"{branch: main, increment: bad}", "{branch: main, increment: patch}, {branch: 'm*', increment: minor}", "{branch: '[', increment: patch}"} {
		save(t, ".gakinn.yaml", configText+"bump: {type: branch, rules: ["+rules+"]}\n")
		var out, err bytes.Buffer
		if Run([]string{"doctor"}, &out, &err) == 0 {
			t.Errorf("accepted %s", rules)
		}
	}
}

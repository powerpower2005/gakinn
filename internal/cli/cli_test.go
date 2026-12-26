package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/powerpower2005/gakinn/internal/record"
)

const configText = `project: client
base: "1.2.3" # keep this comment
format: "{{.Base}}-{{.Branch}}.{{.Revision}}.{{.Commit}}"
source: {type: local, run-id-env: BUILD_KEY}
counter: {type: local}
store: {type: file}
`

func save(t *testing.T, path, s string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(s), 0600); err != nil {
		t.Fatal(err)
	}
}
func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
func git(t *testing.T, args ...string) string {
	t.Helper()
	b, err := exec.Command("git", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", args, err, b)
	}
	return strings.TrimSpace(string(b))
}
func fixture(t *testing.T) {
	t.Helper()
	t.Chdir(t.TempDir())
	t.Setenv("BUILD_KEY", "run-1")
	for _, key := range []string{"CI", "GITHUB_ACTIONS", "JENKINS_URL", "TEAMCITY_VERSION", "TF_BUILD"} {
		t.Setenv(key, "")
	}
	git(t, "init", "-q", "-b", "main")
	git(t, "-c", "user.name=Test", "-c", "user.email=test@example.org", "-c", "commit.gpgsign=false", "commit", "-q", "--allow-empty", "-m", "initial")
	save(t, ".gakinn.yaml", configText)
}
func run(t *testing.T, args ...string) string {
	t.Helper()
	var out, stderr bytes.Buffer
	if n := Run(args, &out, &stderr); n != 0 {
		t.Fatalf("%v exit %d: %s", args, n, stderr.String())
	}
	return strings.TrimSpace(out.String())
}
func fail(t *testing.T, want string, args ...string) {
	t.Helper()
	var out, stderr bytes.Buffer
	if n := Run(args, &out, &stderr); n != 1 || out.Len() != 0 || !strings.Contains(stderr.String(), want) {
		t.Fatalf("%v = %d, out %q, err %q, want %s", args, n, out.String(), stderr.String(), want)
	}
}
func appendFile(t *testing.T, platform, uri string) {
	t.Helper()
	run(t, "append", "--name", "client", "--type", "archive", "--platform", platform, "--uri", uri)
}

func TestPipeline(t *testing.T) {
	fixture(t)
	id := run(t, "generate")
	if id != "1.2.3-main.1."+git(t, "rev-parse", "HEAD")[:7] {
		t.Fatal(id)
	}
	original := read(t, "version.json")
	appendFile(t, "linux/amd64", "https://example.org/linux")
	linux := read(t, "version.json")
	if run(t, "generate") != id || read(t, "version.json") != linux {
		t.Fatal("retry changed working record")
	}
	save(t, "linux.json", linux)
	save(t, "version.json", original)
	appendFile(t, "windows/amd64", "https://example.org/windows")
	run(t, "append", "--from", "linux.json", "--from", "linux.json")
	run(t, "publish")
	published := run(t, "get", id)
	var got record.Record
	if err := json.Unmarshal([]byte(published), &got); err != nil || len(got.Artifacts) != 2 || got.PublishedAt == nil {
		t.Fatal(published)
	}
	for _, field := range []string{"counterType", "targetStoreId", "counterId", "run-1", "counterScope"} {
		if strings.Contains(published, field) {
			t.Fatalf("internal field leaked: %s", field)
		}
	}
	run(t, "publish")
	if run(t, "get", id) != published {
		t.Fatal("duplicate changed original")
	}
	appendFile(t, "windows/amd64", "https://example.org/replacement")
	fail(t, "CONFLICT", "publish")
	if run(t, "get", id) != published {
		t.Fatal("conflict mutated published record")
	}
	t.Setenv("BUILD_KEY", "run-2")
	next := run(t, "generate")
	if !strings.Contains(next, "main.2.") {
		t.Fatal(next)
	}
	run(t, "publish")
	if run(t, "latest", "--branch", "main") != next {
		t.Fatal("latest mismatch")
	}
	page := run(t, "list", "--json", "--limit", "1", "--before", next)
	if !strings.Contains(page, id) || strings.Contains(page, next) || strings.Contains(page, "sequence") {
		t.Fatal(page)
	}
	if run(t, "list", "--json", "--branch", "missing") != "[]" {
		t.Fatal("empty list")
	}
	// Read from a separate working directory with an explicit config.
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	if run(t, "--config", filepath.Join(dir, ".gakinn.yaml"), "get", id) != published {
		t.Fatal("offline read")
	}
}

func TestMergeAllOrNothing(t *testing.T) {
	fixture(t)
	run(t, "generate")
	original := read(t, "version.json")
	appendFile(t, "linux", "first")
	save(t, "a.json", read(t, "version.json"))
	appendFile(t, "linux", "second")
	save(t, "b.json", read(t, "version.json"))
	save(t, "version.json", original)
	fail(t, "CONFLICT", "append", "--from", "a.json", "--from", "b.json")
	if read(t, "version.json") != original {
		t.Fatal("partial merge")
	}
	t.Setenv("BUILD_KEY", "new")
	run(t, "generate")
	fail(t, "another build", "append", "--from", "a.json")
}

func TestTargetAndIssuer(t *testing.T) {
	fixture(t)
	run(t, "generate")
	save(t, "other.yaml", strings.Replace(configText, "type: file", "type: file, path: other", 1))
	run(t, "--config", "other.yaml", "store", "init", "--target", "store")
	fail(t, "STORE_MISMATCH", "--config", "other.yaml", "publish")
	run(t, "publish")
	save(t, "other.yaml", strings.Replace(configText, "type: local}", "type: local, path: alternate}", 1))
	save(t, "init.yaml", "base: 1.2.3\ncounter: {type: local, path: alternate}\nrecord: other.json\n")
	run(t, "--config", "init.yaml", "generate")
	fail(t, "COUNTER_MISMATCH", "--config", "other.yaml", "generate")
}

func TestUnboundRecord(t *testing.T) {
	fixture(t)
	save(t, ".gakinn.yaml", "project: client\nbase: 0.1.0\ncounter: {type: none}\n")
	v := run(t, "generate")
	fail(t, "configure store", "publish")
	save(t, ".gakinn.yaml", "project: client\nstore: {type: file}\n")
	id := run(t, "store", "init", "--target", "store")
	fail(t, "--target-store-id", "publish")
	fail(t, "STORE_MISMATCH", "publish", "--target-store-id", "wrong")
	run(t, "publish", "--target-store-id", id)
	if run(t, "latest", "--branch", "main") != v {
		t.Fatal("latest without counter")
	}
}

func TestBump(t *testing.T) {
	fixture(t)
	for unit, want := range map[string]string{"major": "2.0.0", "minor": "1.3.0", "patch": "1.2.4"} {
		if run(t, "bump", unit) != want {
			t.Fatal(unit)
		}
	}
	fail(t, "--from", "bump", "minor", "--write")
	if read(t, ".gakinn.yaml") != configText {
		t.Fatal("preview changed file")
	}
	for range 2 {
		if run(t, "bump", "patch", "--write", "--from", "1.2.3") != "1.2.4" {
			t.Fatal("bump")
		}
	}
	fail(t, "CONFLICT", "bump", "minor", "--from", "1.2.3", "--write")
	if !strings.Contains(read(t, ".gakinn.yaml"), "# keep this comment") {
		t.Fatal("comment lost")
	}
	if !strings.HasPrefix(run(t, "generate"), "1.2.4-") {
		t.Fatal("base not updated")
	}
}

func TestTagFallbackAndValidation(t *testing.T) {
	fixture(t)
	save(t, ".gakinn.yaml", "counter: {type: none}\n")
	if !strings.HasPrefix(run(t, "generate"), "0.0.0-") {
		t.Fatal("missing tag fallback")
	}
	git(t, "tag", "v1.0.3")
	if !strings.HasPrefix(run(t, "generate"), "1.0.3-") {
		t.Fatal("tag missing")
	}
	git(t, "tag", "1.1.0")
	fail(t, "ambiguous", "generate")
	save(t, ".gakinn.yaml", "unexpected: x\n")
	fail(t, "unknown", "generate")
	save(t, ".gakinn.yaml", "base: 1.0.0\nbase: 1.1.0\n")
	fail(t, "duplicate", "generate")
	save(t, ".gakinn.yaml", "base: 0.0.1\ncounter: {type: none}\nformat: '{{.Revision}}'\n")
	fail(t, "unavailable", "generate")
}

func TestJSONFailure(t *testing.T) {
	fixture(t)
	run(t, "store", "init", "--target", "store")
	var out, stderr bytes.Buffer
	if Run([]string{"--debug", "get", "missing"}, &out, &stderr) != 1 || out.Len() != 0 {
		t.Fatal("bad exit or stdout")
	}
	var msg struct{ Code string }
	if json.Unmarshal(stderr.Bytes(), &msg) != nil || msg.Code != "NOT_FOUND" {
		t.Fatal(stderr.String())
	}
}

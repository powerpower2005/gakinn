// Package integration runs the installed binaries against a disposable bare remote.
package integration

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"
)

func TestPipeline(t *testing.T) {
	if os.Getenv("GAKINN_E2E") != "1" {
		t.Skip("set GAKINN_E2E=1 for the executable tests")
	}
	root := t.TempDir()
	suffix := ""
	if runtime.GOOS == "windows" {
		suffix = ".exe"
	}
	exe := filepath.Join(root, "gakinn"+suffix)
	run := func(dir, runID string, args ...string) string {
		t.Helper()
		cmd := exec.Command(args[0], args[1:]...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "PATH="+root+string(os.PathListSeparator)+os.Getenv("PATH"), "GITHUB_ACTIONS=true", "GITHUB_REPOSITORY_ID=333", "GITHUB_RUN_ID="+runID, "GITHUB_RUN_ATTEMPT=1", "GITHUB_REF_NAME=main", "GITHUB_REPOSITORY=demo/"+filepath.Base(dir))
		b, e := cmd.CombinedOutput()
		if e != nil {
			t.Fatalf("%v: %v %s", args, e, b)
		}
		return strings.TrimSpace(string(b))
	}
	run(".", "", "go", "build", "-o", root+string(os.PathSeparator), "../cmd/...")
	remote := filepath.Join(root, "versions.git")
	run(root, "", "git", "init", "--bare", remote)
	config := func(project string) string {
		return fmt.Sprintf("project: %s\nsource: github-actions\nbase: 1.0.0\nformat: '{{.Base}}.{{.Revision}}'\nstore: {type: git, remote: %q}\ncounter: {type: git, remote: %q}\nexporters:\n  gitops: {type: kubernetes, namespace: team, mode: render}\n", project, remote, remote)
	}
	save := func(path, data string) {
		if e := os.WriteFile(path, []byte(data), 0600); e != nil {
			t.Fatal(e)
		}
	}
	save(filepath.Join(root, ".gakinn.yaml"), config("suite"))
	run(root, "1", exe, "store", "init")
	run(root, "1", exe, "plugin", "check")
	build := func(name, runID string) string {
		dir := filepath.Join(root, name)
		if _, e := os.Stat(dir); os.IsNotExist(e) {
			run(root, "", "git", "init", "-b", "main", dir)
			run(dir, "", "git", "-c", "user.name=Test", "-c", "user.email=test@example.org", "-c", "commit.gpgsign=false", "commit", "--allow-empty", "-m", "first")
			save(filepath.Join(dir, ".gakinn.yaml"), config(name))
		}
		v := run(dir, runID, exe, "generate")
		run(dir, runID, exe, "append", "--name", "bin", "--platform", "linux", "--type", "archive", "--uri", "https://example.org/"+name+"/"+runID)
		run(dir, runID, exe, "publish")
		return v
	}
	w := build("worker", "1")
	for i := 1; i <= 2; i++ {
		id := fmt.Sprint(i)
		v := build("api", id)
		recipe := fmt.Sprintf("product: suite\nversion: 'v%s'\ncomponents:\n- {name: api, project: api, version: '%s', artifacts: [{name: bin, platform: linux}]}\n- {name: worker, project: worker, version: '%s', artifacts: [{name: bin, platform: linux}]}\n", id, v, w)
		save(filepath.Join(root, "product.yaml"), recipe)
		sha := run(root, id, exe, "product", "compose", "-f", "product.yaml", "-o", "product.lock.json")
		b, e := os.ReadFile(filepath.Join(root, "product.lock.json"))
		if e != nil || fmt.Sprintf("%x", sha256.Sum256(b)) != sha {
			t.Fatal("checksum", e)
		}
		run(root, id, exe, "product", "publish", "-f", "product.lock.json", "--expected-sha256", sha)
	}
	if v := run(root, "", exe, "product", "latest", "--product", "suite"); v != "v2" {
		t.Fatal(v)
	}
	old := run(root, "", exe, "product", "get", "--product", "suite", "v1")
	if !strings.Contains(old, "api/1") || !strings.Contains(old, "worker/1") || strings.Contains(old, "counterId") {
		t.Fatal(old)
	}
	cr := run(root, "", exe, "export", "--target", "gitops", "--product", "suite", "--version", "v1")
	var obj struct{ Spec map[string]any }
	if e := yaml.Unmarshal([]byte(cr), &obj); e != nil {
		t.Fatal(e)
	}
	b, _ := json.Marshal(obj.Spec)
	var orig map[string]any
	json.Unmarshal([]byte(old), &orig)
	canonical, _ := json.Marshal(orig)
	if string(b) != string(canonical) {
		t.Fatalf("export mismatch\n%s\n%s", b, canonical)
	}
	restored := filepath.Join(root, "restored.git")
	run(root, "", "git", "clone", "--mirror", remote, restored)
	save(filepath.Join(root, ".gakinn.yaml"), strings.ReplaceAll(config("suite"), "versions.git", "restored.git"))
	if got := run(root, "", exe, "product", "get", "--product", "suite", "v1"); got != old {
		t.Fatal("restore mismatch")
	}
	if got := run(root, "", exe, "product", "latest", "--product", "suite"); got != "v2" {
		t.Fatal("restore latest", got)
	}
	api := filepath.Join(root, "api")
	save(filepath.Join(api, ".gakinn.yaml"), strings.ReplaceAll(config("api"), "versions.git", "restored.git"))
	if got := run(api, "3", exe, "generate"); got != "1.0.0.3" {
		t.Fatal("restore next counter", got)
	}
	if got := run(api, "3", exe, "generate"); got != "1.0.0.3" {
		t.Fatal("restore retry", got)
	}
}

func TestTwentyProcesses(t *testing.T) {
	if os.Getenv("GAKINN_STRESS") != "1" {
		t.Skip("set GAKINN_STRESS=1 for the concurrent Git test")
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "gakinn")
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	run := func(at string, args ...string) {
		cmd := exec.Command(args[0], args[1:]...)
		cmd.Dir = at
		if b, e := cmd.CombinedOutput(); e != nil {
			t.Fatal(e, string(b))
		}
	}
	run(".", "go", "build", "-o", exe, "../cmd/gakinn")
	run(dir, "git", "init", "--bare", "data.git")
	run(dir, "git", "init", "-b", "main")
	run(dir, "git", "-c", "user.name=Test", "-c", "user.email=test@example.org", "-c", "commit.gpgsign=false", "commit", "--allow-empty", "-m", "test")
	var wg sync.WaitGroup
	results := make(chan string, 20)
	times := make([]time.Duration, 20)
	for i := range 20 {
		cfg := fmt.Sprintf("%d.yaml", i)
		content := fmt.Sprintf("project: test\nsource: {type: local, run-id-env: RUN_NUMBER}\nbase: 1.0.0\nformat: '{{.Revision}}'\nrecord: %d.json\ncounter: {type: git, remote: ./data.git, retry: {maxAttempts: 30, timeout: 60s}}\n", i)
		if os.Getenv("GAKINN_ISOLATED") == "1" && os.Getenv("GAKINN_DEFAULT_TIMEOUT") != "1" {
			content = strings.Replace(content, "timeout: 60s", "timeout: 240s", 1)
		}
		if e := os.WriteFile(filepath.Join(dir, cfg), []byte(content), 0600); e != nil {
			t.Fatal(e)
		}
		if i == 0 {
			run(dir, exe, "--config", cfg, "store", "init")
		}
	}
	start := time.Now()
	for i := range 20 {
		wg.Go(func() {
			cmd := exec.Command(exe, "--config", fmt.Sprintf("%d.yaml", i), "generate")
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), fmt.Sprintf("RUN_NUMBER=run%d", i))
			if os.Getenv("GAKINN_ISOLATED") == "1" {
				tmp := filepath.Join(dir, fmt.Sprintf("runner-%d", i))
				if e := os.Mkdir(tmp, 0700); e != nil {
					t.Error(e)
					return
				}
				cmd.Env = append(cmd.Env, "TMPDIR="+tmp, "TEMP="+tmp, "TMP="+tmp)
			}

			started := time.Now()
			b, e := cmd.CombinedOutput()
			times[i] = time.Since(started)
			if e != nil {
				t.Errorf("runner %d: %v: %s", i, e, b)
				return
			}
			results <- strings.TrimSpace(string(b))
		})
	}
	wg.Wait()
	close(results)
	seen := map[string]bool{}
	for v := range results {
		seen[v] = true
	}
	for i := 1; i <= 20; i++ {
		if !seen[fmt.Sprint(i)] {
			t.Errorf("missing %d", i)
		}
	}
	slices.Sort(times)
	t.Logf("20 processes, %d distinct numbers in %s p50=%v p95=%v", len(seen), time.Since(start), times[9], times[18])
}

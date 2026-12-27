package integration

import (
	"fmt"
	"go.yaml.in/yaml/v3"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func TestParallelWorkflow(t *testing.T) {
	for _, path := range []string{"../.github/workflows/parallel.yml", "../.github/workflows/ci.yml"} {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var workflow struct{ Jobs map[string]any }
		if err = yaml.Unmarshal(b, &workflow); err != nil || len(workflow.Jobs) == 0 {
			t.Fatal(path, err)
		}
	}
}

// Artifact platform names are part of the publish contract. The Linux
// platform needs an Ubuntu runner.
func TestParallelBuildRunners(t *testing.T) {
	data, err := os.ReadFile("../.github/workflows/parallel.yml")
	if err != nil {
		t.Fatal(err)
	}
	var workflow struct {
		Jobs struct {
			Build struct {
				RunsOn   string `yaml:"runs-on"`
				Strategy struct {
					Matrix struct {
						Include []struct{ Platform, Runner string }
					}
				}
			}
		}
	}
	if err := yaml.Unmarshal(data, &workflow); err != nil {
		t.Fatal(err)
	}
	build := workflow.Jobs.Build
	if build.RunsOn != "${{ matrix.runner }}" {
		t.Fatalf("unexpected build runner expression %q", build.RunsOn)
	}
	expected := map[string]string{"linux": "ubuntu-latest", "windows": "windows-latest"}
	for _, job := range build.Strategy.Matrix.Include {
		if runner, ok := expected[job.Platform]; !ok || job.Runner != runner {
			t.Fatalf("unexpected platform/runner pair %q/%q", job.Platform, job.Runner)
		}
		delete(expected, job.Platform)
	}
	if len(expected) != 0 {
		t.Fatalf("missing build platforms: %v", expected)
	}
}

func TestParallelAcceptance(t *testing.T) {
	if os.Getenv("GAKINN_E2E") != "1" {
		t.Skip("executable acceptance")
	}
	root := t.TempDir()
	suffix := ""
	if runtime.GOOS == "windows" {
		suffix = ".exe"
	}
	exe := filepath.Join(root, "gakinn"+suffix)
	gate := filepath.Join(root, "ci-check"+suffix)
	if out, e := exec.Command("go", "build", "-o", root+string(filepath.Separator), "../cmd/gakinn", "../tools/ci-check").CombinedOutput(); e != nil {
		t.Fatal(e, string(out))
	}
	target := filepath.Join(root, "examples")
	if err := os.Mkdir(target, 0700); err != nil {
		t.Fatal(err)
	}
	cfg, err := os.ReadFile("../examples/parallel.yaml")
	if err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(target, "parallel.yaml")
	if err = os.WriteFile(config, cfg, 0600); err != nil {
		t.Fatal(err)
	}
	run := func(dir string, args ...string) error {
		if args[0] == exe {
			args = append([]string{exe, "--config", "examples/parallel.yaml"}, args[1:]...)
		}
		cmd := exec.Command(args[0], args[1:]...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GITHUB_REPOSITORY_ID=345", "GITHUB_ACTIONS=true", "GITHUB_REPOSITORY=example/app", "GITHUB_REF_NAME=main", "GITHUB_REF=refs/heads/main", "GITHUB_SERVER_URL=https://github.com", "GITHUB_HEAD_REF=", "GITHUB_EVENT_NAME=push", "GITHUB_RUN_ID=55", "GITHUB_RUN_ATTEMPT=1")
		if b, e := cmd.CombinedOutput(); e != nil {
			return fmt.Errorf("%v: %w: %s", args, e, b)
		}
		return nil
	}
	must := func(args ...string) {
		t.Helper()
		if e := run(root, args...); e != nil {
			t.Fatal(e)
		}
	}
	must("git", "init", "-b", "main")
	must("git", "remote", "add", "origin", "https://github.com/example/app.git")
	must("git", "-c", "user.name=Test", "-c", "user.email=test@example.org", "-c", "commit.gpgsign=false", "commit", "--allow-empty", "-m", "initial")
	must("git", "init", "--bare", "ci-data.git")
	must(exe, "store", "init")
	must(exe, "generate")
	must(gate, "build")
	seed, e := os.ReadFile(filepath.Join(root, "version.json"))
	if e != nil {
		t.Fatal(e)
	}
	var wg sync.WaitGroup
	for _, platform := range []string{"linux", "windows"} {
		cfg := strings.Replace(string(cfg), "../version.json", "../"+platform+".json", 1)
		if err = os.WriteFile(filepath.Join(target, platform+".yaml"), []byte(cfg), 0600); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(root, platform+".json"), seed, 0600); err != nil {
			t.Fatal(err)
		}
		wg.Go(func() {
			cmd := exec.Command(exe, "--config", "examples/"+platform+".yaml", "append", "--name", "gakinn", "--platform", platform, "--type", "binary", "--uri", "https://example.org/"+platform+"/attempt-2", "--file", "version.json")
			cmd.Dir = root
			if b, e := cmd.CombinedOutput(); e != nil {
				t.Error(e, string(b))
			}
		})
	}
	wg.Wait()
	must(exe, "append", "--from", "linux.json")
	if run(root, gate, "publish") == nil {
		t.Fatal("missing Windows output accepted")
	}
	must(exe, "append", "--from", "windows.json")
	must(gate, "publish")
	must(exe, "publish")
	must("git", "-c", "user.name=Test", "-c", "user.email=test@example.org", "-c", "commit.gpgsign=false", "commit", "--allow-empty", "-m", "changed checkout")
	if run(root, gate, "build") == nil {
		t.Fatal("wrong checkout accepted")
	}
}

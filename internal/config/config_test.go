package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExample(t *testing.T) {
	c, err := Load("../../examples/local.yaml", true)
	if err != nil || c.Project != "client" || c.Base != "0.3.2" || c.Store.Type == "" || c.Counter.Type == "" {
		t.Fatal(c, err)
	}
}

func TestRejectInvalidInput(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	for _, raw := range []string{
		"store: {type: git, path: bad}", "counter: {type: none, path: a}",
		"store: {type: file, path: .}", "record: config.yaml",
		"base: 123", "project: ../path", "base: 1.2.3\n---\nbase: 1.2.4",
		"counter: {type: local, single-writer: 'true'}",
		"store: {type: file, path: shared}\ncounter: {type: local, path: shared/sub}",
	} {
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path, true); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
}

func TestDefaults(t *testing.T) {
	t.Setenv("GITHUB_ACTIONS", "")
	path := filepath.Join(t.TempDir(), "missing.yaml")
	for _, ci := range []string{"true", "false"} {
		t.Setenv("CI", ci)
		c, err := Load(path, false)
		if err != nil || c.Store.Type != "" || (c.Counter.Type == "") != (ci == "true") {
			t.Fatal(c, err)
		}
	}
}
func TestOutputOutsideLocalRemote(t *testing.T) {
	dir := t.TempDir()
	c := Config{}
	c.Store.Remote = filepath.Join(dir, "repo.git")
	if c.CheckOutput(filepath.Join(c.Store.Remote, "HEAD")) == nil {
		t.Fatal("bare repository is not protected")
	}
	if err := c.CheckOutput(filepath.Join(dir, "lock.json")); err != nil {
		t.Fatal(err)
	}
}

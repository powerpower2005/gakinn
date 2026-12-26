package main

import (
	"strings"
	"testing"

	"github.com/powerpower2005/gakinn/internal/record"
)

func TestCollectionPolicy(t *testing.T) {
	var w record.Work
	w.Git.Repository = "demo"
	w.Git.Commit = strings.Repeat("a", 40)
	w.Git.Branch = "main"
	check := func(stage, event, head, origin string) error {
		return verify(w, head, origin, "org/demo", "https://github.com", event, "refs/heads/main", stage)
	}
	origin := "https://github.com/org/demo.git"
	if check("build", "push", strings.Repeat("b", 40), origin) == nil || check("build", "push", w.Git.Commit, "https://github.com/fork/demo") == nil {
		t.Fatal("wrong checkout accepted")
	}
	var size uint64 = 12
	for _, p := range []string{"linux", "windows"} {
		if check("publish", "push", w.Git.Commit, origin) == nil {
			t.Error("missing artifact accepted")
		}
		w.Artifacts = append(w.Artifacts, record.Artifact{Name: "gakinn", Platform: p, Size: &size, Digest: "sha256:" + strings.Repeat("a", 64)})
	}
	if check("publish", "pull_request", w.Git.Commit, origin) == nil {
		t.Fatal("PR accepted")
	}
	if e := check("publish", "push", w.Git.Commit, origin); e != nil {
		t.Fatal(e)
	}
}

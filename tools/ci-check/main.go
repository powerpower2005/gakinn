// Command ci-check enforces the sample GitHub Actions pipeline's release policy.
// Keep organization-specific upload and gate decisions outside the core CLI.
package main

import (
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path"
	"strings"

	"github.com/powerpower2005/gakinn/internal/record"
	"github.com/powerpower2005/gakinn/internal/source"
)

func verify(w record.Work, head, origin, repository, server, event, ref, stage string) error {
	if server == "" || repository == "" || strings.TrimSuffix(origin, ".git") != strings.TrimRight(server, "/")+"/"+repository || path.Base(repository) != w.Git.Repository || w.Git.Commit != head {
		return errors.New("checkout differs from original repository or commit")
	}
	if stage == "build" {
		return nil
	}
	if stage != "publish" || event != "push" || ref != "refs/heads/main" || w.Git.Branch != "main" {
		return errors.New("publication requires a trusted main push")
	}
	required := map[string]bool{"linux": true, "windows": true}
	for _, a := range w.Artifacts {
		if a.Name != "gakinn" || !required[a.Platform] || a.Digest == "" || a.Size == nil || *a.Size == 0 {
			return fmt.Errorf("invalid output %s/%s", a.Name, a.Platform)
		}
		delete(required, a.Platform)
	}
	if len(required) != 0 {
		return errors.New("missing required platform")
	}
	return nil
}
func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: ci-check build|publish")
	}
	w, e := record.Read("version.json")
	if e != nil {
		log.Fatal(e)
	}
	git, e := source.Checkout()
	if e != nil {
		log.Fatal(e)
	}
	origin, e := exec.Command("git", "remote", "get-url", "origin").Output()
	if e != nil {
		log.Fatal(e)
	}
	if e = verify(w, git.Commit, strings.TrimSpace(string(origin)), os.Getenv("GITHUB_REPOSITORY"), os.Getenv("GITHUB_SERVER_URL"), os.Getenv("GITHUB_EVENT_NAME"), os.Getenv("GITHUB_REF"), os.Args[1]); e != nil {
		log.Fatal(e)
	}
}

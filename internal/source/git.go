// Package source resolves the exact local Git checkout used to build.
package source

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/powerpower2005/gakinn/internal/i18n"
)

type Git struct {
	Repository string `json:"repository"`
	Branch     string `json:"branch"`
	Commit     string `json:"commit"`
}

func git(args ...string) (string, error) {
	b, err := exec.Command("git", args...).Output()
	if err != nil {
		return "", i18n.Errorf("git %s failed (check repository and history): %w", args[0], err)
	}
	return strings.TrimSpace(string(b)), nil
}

func Root() string {
	s, _ := git("rev-parse", "--show-toplevel")
	return filepath.FromSlash(s)
}

func Checkout() (Git, error) {
	rev, err := git("rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return Git{}, err
	}
	branch, err := git("rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return Git{}, err
	}
	if branch == "HEAD" {
		branch = "detached"
	}
	return Git{filepath.Base(Root()), branch, rev}, nil
}

var tagName = regexp.MustCompile(`^v?([0-9]+\.[0-9]+\.[0-9]+)$`)

// NearestTag measures shortest parent distance, including both sides of merges.
func NearestTag(head string) (string, error) {
	refs, err := git("for-each-ref", "--format=%(refname:strip=2) %(objectname) %(*objectname)", "refs/tags")
	if err != nil {
		return "", err
	}
	tags := map[string][]string{}
	for _, line := range strings.Split(refs, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		if m := tagName.FindStringSubmatch(f[0]); m != nil {
			id := f[len(f)-1]
			tags[id] = append(tags[id], m[1])
		}
	}
	shallow, err := git("rev-parse", "--is-shallow-repository")
	if err != nil {
		return "", err
	}
	if len(tags) > 0 {
		log, err := git("rev-list", "--parents", head)
		if err != nil {
			return "", err
		}
		parents := map[string][]string{}
		for _, line := range strings.Split(log, "\n") {
			f := strings.Fields(line)
			if len(f) > 0 {
				parents[f[0]] = f[1:]
			}
		}
		seen := map[string]bool{head: true}
		for layer := []string{head}; len(layer) > 0; {
			var next []string
			var base string
			for _, id := range layer {
				for _, t := range tags[id] {
					if base != "" && t != base {
						return "", fmt.Errorf("ambiguous nearest version tags, set base explicitly")
					}
					base = t
				}
				for _, p := range parents[id] {
					if !seen[p] {
						seen[p] = true
						next = append(next, p)
					}
				}
			}
			if base != "" {
				return base, nil
			}
			layer = next
		}
	}
	if shallow == "true" {
		return "", fmt.Errorf("shallow history: fetch tags and history or specify base")
	}
	return "", nil
}

package main

import "testing"

func TestPriority(t *testing.T) {
	m := []string{"docs: setup", "fix(api): timeout", "feat: support", "fix!: remove option"}
	for i, want := range []string{"none", "patch", "minor", "major"} {
		if decide(m[:i+1]) != want {
			t.Fatal(i)
		}
	}
}

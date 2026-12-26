package main

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/powerpower2005/gakinn/internal/i18n"
	"github.com/powerpower2005/gakinn/internal/plugin"
)

func decide(messages []string) string {
	breaking := regexp.MustCompile(`^[a-zA-Z]+(\([^)]+\))?!:|(?m)^BREAKING[ -]CHANGE:`)
	feature := regexp.MustCompile(`^feat(\([^)]+\))?:`)
	fix := regexp.MustCompile(`^fix(\([^)]+\))?:`)
	value := "none"
	for _, s := range messages {
		s = strings.TrimSpace(s)
		switch {
		case breaking.MatchString(s):
			return "major"
		case feature.MatchString(s):
			value = "minor"
		case fix.MatchString(s) && value == "none":
			value = "patch"
		}
	}
	return value
}
func main() {
	var req plugin.Request
	if len(os.Args) != 2 || json.NewDecoder(os.Stdin).Decode(&req) != nil || req.Protocol != 1 {
		fmt.Fprintln(os.Stderr, i18n.Environment().Text("expected protocol 1"))
		os.Exit(1)
	}
	enc := json.NewEncoder(os.Stdout)
	switch os.Args[1] {
	case "info":
		enc.Encode(plugin.Info{Protocol: 1})
	case "decide":
		var x struct{ Messages []string }
		if json.Unmarshal(req.Input, &x) != nil {
			os.Exit(1)
		}
		enc.Encode(map[string]string{"increment": decide(x.Messages)})
	default:
		os.Exit(1)
	}
}

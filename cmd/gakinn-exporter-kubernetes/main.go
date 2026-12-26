package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/powerpower2005/gakinn/internal/i18n"
	"github.com/powerpower2005/gakinn/internal/kube"
	"github.com/powerpower2005/gakinn/internal/plugin"
	"github.com/powerpower2005/gakinn/internal/record"
)

type kubectl struct{ context, namespace string }

func (k kubectl) call(out any, data []byte, args ...string) error {
	args = append([]string{"--context=" + k.context, "--namespace=" + k.namespace, "--request-timeout=10s"}, args...)
	args = append(args, "--output=json")
	cmd := exec.Command("kubectl", args...)
	cmd.Stdin = bytes.NewReader(data)
	b, e := cmd.Output()
	if e != nil {
		var exit *exec.ExitError
		if errors.As(e, &exit) {
			return i18n.Errorf("kubectl %s: %s", k.context, bytes.TrimSpace(exit.Stderr))
		}
		return e
	}
	if len(bytes.TrimSpace(b)) == 0 {
		return kube.Missing
	}
	return json.Unmarshal(b, out)
}
func (k kubectl) Definition(p string) (d kube.Definition, e error) {
	e = k.call(&d, nil, "get", "crd", p+".gakinn.io", "--ignore-not-found")
	return
}
func (k kubectl) Get(r kube.Resource) (out kube.Resource, e error) {
	e = k.call(&out, nil, "get", r.Plural()+".gakinn.io", r.Meta.Name, "--ignore-not-found")
	return
}
func (k kubectl) Create(r kube.Resource, dry bool) (out kube.Resource, e error) {
	args := []string{"create", "--validate=strict", "-f", "-"}
	if dry {
		args = append(args, "--dry-run=server")
	}
	b, e := json.Marshal(r)
	if e != nil {
		return out, e
	}
	e = k.call(&out, b, args...)
	return
}
func run() error {
	var req plugin.Request
	if len(os.Args) != 2 || json.NewDecoder(os.Stdin).Decode(&req) != nil || req.Protocol != 1 {
		return errors.New("expected protocol 1")
	}
	enc := json.NewEncoder(os.Stdout)
	if os.Args[1] == "info" {
		return enc.Encode(plugin.Info{Protocol: 1, Kinds: []string{"build", "product"}, Schemas: map[string][]int{"build": {1}, "product": {1}}})
	}
	if os.Args[1] != "export" {
		return errors.New("unknown operation")
	}
	var in struct {
		Kind   string
		Record json.RawMessage
	}
	if e := json.Unmarshal(req.Input, &in); e != nil {
		return e
	}
	for k := range req.Options {
		if k != "context" && k != "mode" && k != "namespace" {
			return i18n.Errorf("invalid option %s", k)
		}
	}
	ns, _ := req.Options["namespace"].(string)
	ctx, _ := req.Options["context"].(string)
	r, e := kube.New(ns, in.Kind, in.Record)
	if e != nil {
		return e
	}
	var output string
	switch req.Options["mode"] {
	case "render":
		// JSON flow values are valid YAML 1.2 and preserve integer and string types.
		b, _ := json.Marshal(r.Spec)
		output = fmt.Sprintf("apiVersion: %s\nkind: %s\nmetadata:\n  name: %q\n  namespace: %q\nspec: %s\n", r.API, r.Kind, r.Meta.Name, ns, b)
	case "create":
		if strings.TrimSpace(ctx) == "" {
			return errors.New("create requires explicit context")
		}
		if _, e = kube.Ensure(kubectl{ctx, ns}, r); e != nil {
			return e
		}
		output = fmt.Sprintf("%s/%s/%s/%s\n", ctx, ns, r.Kind, r.Meta.Name)
	default:
		return errors.New("mode must be render or create")
	}
	return enc.Encode(map[string]string{"output": output})
}
func main() {
	if e := run(); e != nil {
		fmt.Fprintln(os.Stderr, i18n.Environment().Message(e))
		if errors.Is(e, record.Conflict) {
			os.Exit(3)
		}
		os.Exit(1)
	}
}

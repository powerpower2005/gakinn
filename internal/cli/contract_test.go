package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/powerpower2005/gakinn/internal/config"
	"github.com/powerpower2005/gakinn/internal/plugin"
)

// Deliberately well-formed, deterministic, but unrelated to the input.
func TestMain(m *testing.M) {
	if !strings.Contains(filepath.Base(os.Args[0]), "-invalidfixture") {
		// English assertions must not depend on the contributor’s shell settings.
		os.Unsetenv("GAKINN_LANG")
		os.Exit(m.Run())
	}
	var req plugin.Request
	if json.NewDecoder(os.Stdin).Decode(&req) != nil {
		os.Exit(2)
	}
	if req.Protocol != 1 {
		fmt.Fprintln(os.Stderr, "unsupported protocol")
		os.Exit(1)
	}
	switch os.Args[1] {
	case "info":
		fmt.Println(`{"protocol":1,"kinds":["build","product"],"schemas":{"build":[1],"product":[1]}}`)
	case "export":
		fmt.Println(`{"output":"wrong project, version and kind"}`)
	case "decide":
		fmt.Println(`{"increment":"major"}`)
	default:
		os.Exit(2)
	}
}

func TestRejectWrongPluginResults(t *testing.T) {
	path, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GORACE", "atexit_sleep_ms=0")
	for kind, want := range map[string]string{"bump": "expected minor", "exporter": "identity or version"} {
		dst := filepath.Join(dir, "gakinn-"+kind+"-invalidfixture")
		if runtime.GOOS == "windows" {
			dst += ".exe"
		}
		// Windows keeps hard links to the running test binary locked during TempDir cleanup.
		if runtime.GOOS == "windows" || os.Link(path, dst) != nil {
			b, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(dst, b, 0700); err != nil {
				t.Fatal(err)
			}
		}
		if e = checkPlugin(&config.Config{}, plugin.Spec{Type: "invalidfixture", Kind: kind}); e == nil || !strings.Contains(e.Error(), want) {
			t.Fatal(kind, e)
		}
	}
}

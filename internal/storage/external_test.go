package storage

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/powerpower2005/gakinn/internal/plugin"
	"github.com/powerpower2005/gakinn/internal/record"
)

// Run this test binary as a tiny external provider to check the real protocol,
// including process failures and the distinction between exit codes 3 and 4.
func TestMain(m *testing.M) {
	if filepath.Base(os.Args[0]) != "gakinn-store-fixture" && filepath.Base(os.Args[0]) != "gakinn-store-fixture.exe" {
		os.Exit(m.Run())
	}
	var req plugin.Request
	if json.NewDecoder(os.Stdin).Decode(&req) != nil {
		os.Exit(2)
	}
	if req.Protocol != 1 {
		switch req.Options["fault"] {
		case "timeout":
			time.Sleep(4 * time.Second)
		case "invalid":
			fmt.Println("{")
			return
		case "crash":
			os.Exit(1)
		default:
			fmt.Fprintln(os.Stderr, "unsupported protocol")
			os.Exit(1)
		}
	}
	switch os.Args[1] {
	case "info":
		fmt.Println(`{"protocol":1,"schemas":{"product":[1],"build":[1]},"capabilities":["products"]}`)
	case "product-context", "build-context":
		fmt.Println(`{"storeId":"store-test"}`)
	case "latest", "latest-product":
		fmt.Println(`{}`)
	case "list":
		fmt.Println(`[{"branch":"other","version":"v1","sequence":333}]`)
	case "list-products":
		fmt.Println(`[{"version":"v1","revision":1}]`)
	case "put-product", "put":
		os.Exit(3)
	case "get-product", "get":
		os.Exit(4)
	default:
		os.Exit(2)
	}
}

func TestPluginFailureModes(t *testing.T) {
	path, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	dir := t.TempDir()
	dst := filepath.Join(dir, "gakinn-store-fixture")
	if runtime.GOOS == "windows" {
		dst += ".exe"
	}
	// Windows keeps hard links to the running test binary locked during TempDir cleanup.
	if runtime.GOOS == "windows" || os.Link(path, dst) != nil {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(dst, raw, 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GORACE", "atexit_sleep_ms=0")
	s := plugin.Spec{Type: "fixture", Kind: "store"}
	if e = s.Check(); e != nil {
		t.Fatal(e)
	}
	d := Target{Type: "fixture", External: &s}
	if e = Publish(d, "revision", "store-test", sample(2, "store-test")); !errors.Is(e, record.Conflict) {
		t.Fatal(e)
	}
	l := record.Lock{SourceID: "store-test", Mode: "manual", Product: record.Product{Product: "suite", Version: "new", Revision: 2}}
	if e = PutProduct(d, l); !errors.Is(e, record.Conflict) {
		t.Fatal(e)
	}
	_, a := Latest(d, "client", "main")
	_, b := LatestProduct(d, "suite")
	_, c := List(d, "client", "main", "", 1)
	_, f := ListProducts(d, "suite", "", 1)
	for _, err := range []error{a, b, c, f} {
		if !errors.Is(err, record.Storage) {
			t.Fatalf("invalid provider response: %v", err)
		}
	}
	for _, fault := range []string{"invalid", "crash", "timeout"} {
		s.Options = map[string]any{"fault": fault}
		if fault == "timeout" {
			s.Timeout = time.Second
		}
		if e = s.Check(); e == nil {
			t.Fatal("false success", fault)
		}
	}
}

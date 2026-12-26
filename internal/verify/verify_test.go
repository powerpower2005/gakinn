package verify

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/powerpower2005/gakinn/internal/record"
)

func TestTLS(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/denied":
			w.WriteHeader(403)
		case "/missing":
			w.WriteHeader(404)
		default:
			fmt.Fprint(w, "hello")
		}
	}))
	defer server.Close()
	h := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte("hello")))
	n := uint64(5)
	a := record.Artifact{URI: server.URL, Digest: h, Size: &n}
	if x := check(server.Client(), a, "auto"); x.Integrity != "verified" {
		t.Fatal(x)
	}
	n++
	if x := check(server.Client(), a, "integrity"); x.Status != "mismatch" {
		t.Fatal(x)
	}
	a.Size = nil
	a.Digest = ""
	if x := check(server.Client(), a, "integrity"); x.Status != "unsupported" {
		t.Fatal(x)
	}
	for path, want := range map[string]string{"": "available", "/denied": "access_denied", "/missing": "missing"} {
		a.URI = server.URL + path
		if x := check(server.Client(), a, "access"); x.Status != want || x.Integrity != "not_checked" {
			t.Fatal(x)
		}
	}
	a.Type = "oci"
	a.URI = strings.TrimPrefix(server.URL, "https://") + "/demo@" + h
	if x := check(server.Client(), a, "auto"); x.Method != "manifest" || x.Integrity != "verified" {
		t.Fatal(x)
	}
}

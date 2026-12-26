package verify

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/powerpower2005/gakinn/internal/record"
)

type Item struct {
	Name      string `json:"name"`
	Platform  string `json:"platform"`
	Status    string `json:"status"`
	Method    string `json:"verification"`
	Integrity string `json:"integrity"`
}
type Component struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Items  []Item `json:"artifacts"`
}
type Report struct {
	Product    string      `json:"product,omitempty"`
	Project    string      `json:"project,omitempty"`
	Version    string      `json:"version"`
	Mode       string      `json:"mode"`
	Available  bool        `json:"available"`
	Items      *[]Item     `json:"artifacts,omitempty"`
	Components []Component `json:"components,omitempty"`
}

func Attach(a *record.Artifact, path string) error {
	f, e := os.Open(path)
	if e != nil {
		return e
	}
	defer f.Close()
	before, e := f.Stat()
	if e != nil {
		return e
	}
	if !before.Mode().IsRegular() {
		return errors.New("--file requires a regular file")
	}
	h := sha256.New()
	n, e := io.Copy(h, f)
	if e != nil {
		return e
	}
	after, e := os.Stat(path)
	if e != nil {
		return e
	}
	if !os.SameFile(before, after) || n != before.Size() || after.Size() != n || !after.ModTime().Equal(before.ModTime()) {
		return errors.New("file changed while hashing")
	}
	size := uint64(n)
	a.Size = &size
	a.Digest = fmt.Sprintf("sha256:%x", h.Sum(nil))
	return nil
}
func Client() *http.Client {
	return &http.Client{Timeout: 60 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) > 5 || req.URL.Scheme != "https" || req.URL.User != nil {
			return http.ErrUseLastResponse
		}
		if req.URL.Host != via[0].URL.Host {
			req.Header.Del("Authorization")
		}
		return nil
	}}
}
func check(client *http.Client, a record.Artifact, mode string) Item {
	r := Item{a.Name, a.Platform, "unsupported", "access", "not_checked"}
	uri, want := a.URI, a.Digest
	if a.Image() {
		if mode != "access" {
			r.Method = "manifest"
		}
		source, d, ok := strings.Cut(strings.TrimPrefix(uri, "oci://"), "@")
		host, path, valid := strings.Cut(source, "/")
		if !ok || !valid || !strings.HasPrefix(d, "sha256:") || len(d) != 71 || strings.ContainsAny(source, "?#@") || strings.Contains(path, "..") {
			return r
		}
		uri = "https://" + host + "/v2/" + path + "/manifests/" + d
		want = d
	} else if mode == "integrity" || mode == "auto" && a.Size != nil {
		r.Method = "checksum"
		if a.Size == nil || want == "" {
			return r
		}
	}
	u, e := url.Parse(uri)
	if e != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return r
	}
	req, e := http.NewRequest("GET", uri, nil)
	if e != nil {
		return r
	}
	req.Header.Set("Accept-Encoding", "identity")
	if a.Image() {
		req.Header.Set("Accept", "application/vnd.oci.image.manifest.v1+json, application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.v2+json, application/vnd.docker.distribution.manifest.list.v2+json")
	}
	if token := os.Getenv("GAKINN_VERIFY_TOKEN"); token != "" && u.Host == os.Getenv("GAKINN_VERIFY_HOST") {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	r.Status = "unreachable"
	if r.Method == "access" {
		req.Method = "HEAD"
	}
	resp, e := client.Do(req)
	if e != nil {
		return r
	}
	if req.Method == "HEAD" && (resp.StatusCode == 405 || resp.StatusCode == 501) {
		resp.Body.Close()
		req.Method = "GET"
		req.Header.Set("Range", "bytes=0-0")
		resp, e = client.Do(req)
		if e != nil {
			return r
		}
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 401, 403:
		r.Status = "access_denied"
		return r
	case 404, 410:
		r.Status = "missing"
		return r
	case 200, 206:
	default:
		return r
	}
	if r.Method == "access" {
		r.Status = "available"
		return r
	}
	if resp.StatusCode != 200 {
		return r
	}
	h := sha256.New()
	n, e := io.Copy(h, resp.Body)
	if e != nil {
		return r
	}
	if fmt.Sprintf("sha256:%x", h.Sum(nil)) != want || r.Method == "checksum" && uint64(n) != *a.Size {
		r.Status = "mismatch"
		r.Integrity = "failed"
		return r
	}
	r.Status = "available"
	r.Integrity = "verified"
	return r
}
func Run(client *http.Client, mode string, b *record.Record, p *record.Product) Report {
	result := Report{Mode: mode, Available: true}
	group := func(name string, items []record.Artifact) Component {
		c := Component{Name: name, Items: []Item{}}
		if len(items) == 0 {
			result.Available = false
		}
		for _, a := range items {
			x := check(client, a, mode)
			if x.Status != "available" {
				result.Available = false
			}
			if c.Status == "" {
				c.Status = x.Status
			} else if x.Status != c.Status {
				c.Status = "mixed"
			}
			c.Items = append(c.Items, x)
		}
		return c
	}
	if b != nil {
		result.Project = b.Project
		result.Version = b.Version
		g := group("", b.Artifacts)
		result.Items = &g.Items
	} else {
		result.Product = p.Product
		result.Version = p.Version
		result.Available = len(p.Components) > 0
		for _, x := range p.Components {
			result.Components = append(result.Components, group(x.Name, x.Artifacts))
		}
	}
	return result
}

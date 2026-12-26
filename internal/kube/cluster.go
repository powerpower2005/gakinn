package kube

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"time"

	"github.com/powerpower2005/gakinn/internal/i18n"
)

const service = "/var/run/secrets/kubernetes.io/serviceaccount/"

type Cluster struct {
	HTTP                      *http.Client
	URL, Namespace, TokenFile string
	definitions               map[string]Definition
}

func InCluster(ns string) (*Cluster, error) {
	if !dns.MatchString(ns) {
		return nil, fmt.Errorf("invalid namespace")
	}
	b, e := os.ReadFile(service + "ca.crt")
	if e != nil {
		return nil, e
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(b) {
		return nil, fmt.Errorf("invalid CA")
	}
	httpClient := &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, Transport: &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: pool}}}
	return &Cluster{HTTP: httpClient, URL: "https://kubernetes.default.svc", Namespace: ns, TokenFile: service + "token"}, nil
}
func (c *Cluster) request(method, path string, body, out any) error {
	var data []byte
	var err error
	if body != nil {
		data, err = json.Marshal(body)
		if err != nil {
			return err
		}
	}
	req, e := http.NewRequest(method, c.URL+path, bytes.NewReader(data))
	if e != nil {
		return e
	}
	if c.TokenFile != "" {
		b, e := os.ReadFile(c.TokenFile)
		if e != nil {
			return i18n.Errorf("%w: %v", Common, e)
		}
		req.Header.Set("Authorization", "Bearer "+string(bytes.TrimSpace(b)))
	}
	req.Header.Set("Content-Type", "application/json")
	resp, e := c.HTTP.Do(req)
	if e != nil {
		return i18n.Errorf("%w: %v", Common, e)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 404:
		return Missing
	case 401, 403, 429:
		return i18n.Errorf("%w: HTTP %d", Common, resp.StatusCode)
	}
	if resp.StatusCode >= 500 {
		return i18n.Errorf("%w: HTTP %d", Common, resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return i18n.Errorf("%s: HTTP %d", method, resp.StatusCode)
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(out)
}
func (c *Cluster) base(p string) string {
	return "/apis/" + API + "/namespaces/" + c.Namespace + "/" + p
}
func (c *Cluster) Refresh() { c.definitions = map[string]Definition{} }
func (c *Cluster) Definition(p string) (Definition, error) {
	if d, ok := c.definitions[p]; ok {
		return d, nil
	}
	var d Definition
	e := c.request("GET", "/apis/apiextensions.k8s.io/v1/customresourcedefinitions/"+p+".gakinn.io", nil, &d)
	if e == nil {
		if c.definitions == nil {
			c.Refresh()
		}
		c.definitions[p] = d
	}
	return d, e
}
func (c *Cluster) Get(r Resource) (out Resource, e error) {
	e = c.request("GET", c.base(r.Plural())+"/"+r.Meta.Name, nil, &out)
	return
}
func (c *Cluster) Create(r Resource, dry bool) (out Resource, e error) {
	path := c.base(r.Plural()) + "?fieldValidation=Strict"
	if dry {
		path += "&dryRun=All"
	}
	e = c.request("POST", path, r, &out)
	return
}
func (c *Cluster) List(p string, fn func(Resource) error) error {
	next := ""
	for {
		var page struct {
			Items    []Resource
			Metadata struct{ Continue string }
		}
		if e := c.request("GET", c.base(p)+"?limit=100&continue="+url.QueryEscape(next), nil, &page); e != nil {
			return e
		}
		for _, r := range page.Items {
			if e := fn(r); e != nil {
				return e
			}
		}
		next = page.Metadata.Continue
		if next == "" {
			return nil
		}
	}
}
func (c *Cluster) Delete(r Resource) error {
	if r.Meta.UID == "" || r.Meta.ResourceVersion == "" || !dns.MatchString(r.Meta.Name) {
		return fmt.Errorf("missing delete preconditions")
	}
	return c.request("DELETE", c.base(r.Plural())+"/"+r.Meta.Name, map[string]any{"apiVersion": "v1", "kind": "DeleteOptions", "preconditions": map[string]string{"uid": r.Meta.UID, "resourceVersion": r.Meta.ResourceVersion}}, nil)
}

type ConfigMap struct {
	Kind string            `json:"kind"`
	API  string            `json:"apiVersion"`
	Meta json.RawMessage   `json:"metadata"`
	Data map[string]string `json:"data"`
}

func (c *Cluster) State(name string, update *ConfigMap) (ConfigMap, error) {
	var out ConfigMap
	op := "GET"
	var in any
	if !dns.MatchString(name) {
		return out, fmt.Errorf("invalid ConfigMap name")
	}
	if update != nil {
		op = "PUT"
		in = update
	}
	e := c.request(op, "/api/v1/namespaces/"+c.Namespace+"/configmaps/"+name, in, &out)
	return out, e
}

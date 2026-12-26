// Command package creates local development archives. It never publishes.
package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/powerpower2005/gakinn/internal/cli"
)

func archive(platform, arch, bin string) error {
	ext := ".tar.gz"
	name := bin
	if platform == "windows" {
		ext = ".zip"
		name += ".exe"
	}
	dir, err := os.MkdirTemp("", "gakinn-pack-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, name)
	cmd := exec.Command("go", "build", "-trimpath", "-o", path, "./cmd/"+bin)
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS="+platform, "GOARCH="+arch)
	cmd.Stderr = os.Stderr
	if err = cmd.Run(); err != nil {
		return err
	}
	names := []string{name, "LICENSE", "THIRD_PARTY_NOTICES", "CONTRIBUTING.md", "CONTRIBUTING.ko.md", "README.md", "README.ko.md"}
	target := strings.Join([]string{bin, cli.Version, platform, arch}, "_") + ext
	file, err := os.Create(filepath.Join("dist", target))
	if err != nil {
		return err
	}
	defer file.Close()
	h := sha256.New()
	out := io.MultiWriter(file, h)
	var z *zip.Writer
	var gz *gzip.Writer
	var tw *tar.Writer
	if platform == "windows" {
		z = zip.NewWriter(out)
	} else {
		gz = gzip.NewWriter(out)
		tw = tar.NewWriter(gz)
	}
	for _, item := range names {
		source := item
		mode := int64(0644)
		if item == name {
			source = path
			mode = 0755
		}
		contents, e := os.ReadFile(source)
		if e != nil {
			return e
		}
		var w io.Writer
		if z != nil {
			w, e = z.Create(item)
		} else {
			e = tw.WriteHeader(&tar.Header{Name: item, Size: int64(len(contents)), Mode: mode, ModTime: time.Unix(0, 0)})
			w = tw
		}
		if e != nil {
			return e
		}
		if _, e = w.Write(contents); e != nil {
			return e
		}
	}
	if z != nil {
		if err = z.Close(); err != nil {
			return err
		}
	} else {
		if err = tw.Close(); err != nil {
			return err
		}
		if err = gz.Close(); err != nil {
			return err
		}
	}
	if err = file.Sync(); err != nil {
		return err
	}
	_, err = fmt.Fprintf(sums, "%x  %s\n", h.Sum(nil), target)
	fmt.Println(target)
	return err
}

var sums *os.File

func main() {
	if e := os.MkdirAll("dist", 0755); e != nil {
		log.Fatal(e)
	}
	var e error
	sums, e = os.Create("dist/SHA256SUMS")
	if e != nil {
		log.Fatal(e)
	}
	for _, pair := range []string{"windows/amd64", "linux/amd64", "linux/arm64", "darwin/amd64", "darwin/arm64"} {
		platform, arch, _ := strings.Cut(pair, "/")
		for _, cmd := range []string{"gakinn", "gakinn-bump-conventional", "gakinn-exporter-kubernetes"} {
			if e = archive(platform, arch, cmd); e != nil {
				log.Fatal(e)
			}
		}
	}
	if e = sums.Close(); e != nil {
		log.Fatal(e)
	}
}

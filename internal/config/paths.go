package config

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/powerpower2005/gakinn/internal/i18n"
	"github.com/powerpower2005/gakinn/internal/storage"
)

// Resolve the longest existing prefix, including junctions and symlink parents.
func canonical(p string) (string, error) {
	full, e := filepath.Abs(p)
	if e != nil {
		return "", e
	}
	cur := full
	for {
		if _, err := os.Lstat(cur); err == nil {
			real, err := filepath.EvalSymlinks(cur)
			if err != nil {
				return "", err
			}
			tail, err := filepath.Rel(cur, full)
			if err != nil {
				return "", err
			}
			return filepath.Join(real, tail), nil
		} else if !os.IsNotExist(err) {
			return "", err
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", i18n.Errorf("cannot resolve %s", p)
		}
		cur = parent
	}
}

func (c *Config) CheckOutput(dst string, protected ...string) error {
	path, e := canonical(dst)
	if e != nil {
		return e
	}
	if st, err := os.Lstat(dst); err == nil && !st.Mode().IsRegular() {
		return i18n.Errorf("unsafe output %s", dst)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for _, target := range []storage.Target{c.Store, c.Counter} {
		if target.Type != "git" && target.Remote == "" {
			continue
		}
		remote, err := storage.ResolveRemote(ctx, target.Remote)
		if err != nil {
			return err
		}
		if filepath.IsAbs(remote) {
			protected = append(protected, remote)
		}
	}
	for _, p := range append(protected, c.File, c.Record, c.Store.Dir, c.Counter.Dir, c.Store.Recovery, c.Counter.Recovery) {
		if p == "" {
			continue
		}
		resolved, err := canonical(p)
		if err != nil {
			return err
		}
		if strings.EqualFold(path, resolved) || inside(resolved, path) || inside(path, resolved) || strings.EqualFold(path, resolved+".gakinn.lock") {
			return i18n.Errorf("unsafe output %s", dst)
		}
	}
	return nil
}

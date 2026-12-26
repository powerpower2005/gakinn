package fsutil

import (
	"errors"
	"os"
	"path/filepath"
	"sort"

	"github.com/powerpower2005/gakinn/internal/i18n"
)

// WriteBatch stages every output on its own filesystem and publishes the work
// record last. Roll back completed renames on ordinary I/O failures. A crash
// between renames is not an atomic transaction across filesystems.
func WriteBatch(outputs map[string][]byte, last string) error {
	var paths []string
	for p := range outputs {
		if p != last {
			paths = append(paths, p)
		}
	}
	sort.Strings(paths)
	if _, ok := outputs[last]; ok {
		paths = append(paths, last)
	}
	type staged struct {
		path, tmp string
		previous  []byte
		existed   bool
	}
	var files []staged
	defer func() {
		for _, s := range files {
			os.Remove(s.tmp)
		}
	}()
	for _, p := range paths {
		s := staged{path: p}
		mode := os.FileMode(0600)
		st, e := os.Lstat(p)
		if e == nil {
			if !st.Mode().IsRegular() {
				return i18n.Errorf("invalid output %s", p)
			}
			s.existed = true
			mode = st.Mode().Perm()
			s.previous, e = os.ReadFile(p)
			if e != nil {
				return e
			}
		} else if !os.IsNotExist(e) {
			return e
		}
		if e = os.MkdirAll(filepath.Dir(p), 0700); e != nil {
			return e
		}
		f, e := os.CreateTemp(filepath.Dir(p), ".gakinn-batch-*")
		if e != nil {
			return e
		}
		s.tmp = f.Name()
		files = append(files, s)
		if e = f.Chmod(mode); e == nil {
			_, e = f.Write(outputs[p])
		}
		if e == nil {
			e = f.Sync()
		}
		if e = errors.Join(e, f.Close()); e != nil {
			return e
		}
	}
	for i, s := range files {
		if e := os.Rename(s.tmp, s.path); e != nil {
			for j := i - 1; j >= 0; j-- {
				prev := files[j]
				if prev.existed {
					e = errors.Join(e, Write(prev.path, prev.previous))
				} else {
					e = errors.Join(e, os.Remove(prev.path))
				}
			}
			return e
		}
	}
	return nil
}

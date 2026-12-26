// Package fsutil serializes local writers and replaces complete files only.
package fsutil

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/powerpower2005/gakinn/internal/i18n"
)

func Locked(path string, write bool, fn func() error) error {
	return LockedContext(context.Background(), path, write, fn)
}
func LockedContext(ctx context.Context, path string, write bool, fn func() error) error {
	flags := os.O_RDONLY
	if write {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		flags = os.O_CREATE | os.O_RDWR
	}
	f, err := os.OpenFile(path+".gakinn.lock", flags, 0600)
	if err != nil {
		return err
	}
	defer f.Close() // Closing the descriptor also releases the OS lock on process exit.
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		err = lock(f, write, ctx.Done() != nil)
		if err == nil {
			break
		}
		if !busy(err) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(25 * time.Millisecond):
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return fn()
}

func Write(path string, b []byte) error {
	mode := os.FileMode(0600)
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() {
			return i18n.Errorf("refusing to replace non-regular file %s", path)
		}
		mode = info.Mode().Perm()
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".gakinn-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = f.Chmod(mode); err == nil {
		_, err = f.Write(b)
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

func WriteJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return Write(path, append(b, '\n'))
}

func ReadJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return Decode(path, b, v)
}

// ValidateJSON applies the common wire checks without rejecting extension fields.
func ValidateJSON(b []byte) error {
	if !json.Valid(b) {
		return fmt.Errorf("invalid JSON")
	}
	scan := json.NewDecoder(bytes.NewReader(b))
	scan.UseNumber()
	return unique(scan)
}
func Decode(path string, b []byte, v any) error {
	scan := json.NewDecoder(bytes.NewReader(b))
	scan.UseNumber()
	if err := unique(scan); err != nil {
		return i18n.Errorf("%s: %w", path, err)
	}
	var err error
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err = d.Decode(v); err != nil {
		return i18n.Errorf("%s: %w", path, err)
	}
	if d.Decode(new(any)) != io.EOF {
		return i18n.Errorf("%s: trailing JSON data", path)
	}
	return nil
}
func unique(d *json.Decoder) error { return uniqueValue(d, "") }
func uniqueValue(d *json.Decoder, field string) error {
	t, err := d.Token()
	if err != nil {
		return err
	}
	if t == nil && strings.EqualFold(field, "schemaVersion") {
		return fmt.Errorf("schemaVersion must not be null")
	}
	if t != json.Delim('{') && t != json.Delim('[') {
		return nil
	}
	keys := map[string]bool{}
	for d.More() {
		field = ""
		if t == json.Delim('{') {
			k, e := d.Token()
			if e != nil {
				return e
			}
			key, ok := k.(string)
			if !ok || keys[key] {
				return i18n.Errorf("invalid or duplicate key %q", key)
			}
			field = key
			keys[key] = true
		}
		if err := uniqueValue(d, field); err != nil {
			return err
		}
	}
	_, err = d.Token()
	return err
}

package fsutil

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStageBeforePublish(t *testing.T) {
	root := t.TempDir()
	a := filepath.Join(root, "a")
	if err := Write(a, []byte("old")); err != nil {
		t.Fatal(err)
	}
	if err := WriteBatch(map[string][]byte{a: []byte("new"), root: []byte("bad")}, root); err == nil {
		t.Fatal("directory accepted")
	}
	if b, e := os.ReadFile(a); e != nil || string(b) != "old" {
		t.Fatal(string(b), e)
	}
}
func TestLockDeadline(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lock")
	e := Locked(path, true, func() error {
		ctx, cancel := context.WithTimeout(context.Background(), 75*time.Millisecond)
		defer cancel()
		return LockedContext(ctx, path, true, func() error { return errors.New("unexpected entry") })
	})
	if !errors.Is(e, context.DeadlineExceeded) {
		t.Fatal(e)
	}
}

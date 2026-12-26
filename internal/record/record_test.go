package record

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExplicitNullTarget(t *testing.T) {
	data := `{"schemaVersion":1,"project":"client","baseVersion":"1.2.3","version":"v","createdAt":"2026-12-21T10:00:00Z","artifacts":[],"git":{"commit":"38cdcab91234567890abcdef1234567890abcdef","repository":"repo","branch":"main"},"targetStoreId":null}`
	path := filepath.Join(t.TempDir(), "version.json")
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	if w, err := Read(path); err != nil || w.Target != nil {
		t.Fatal(w, err)
	}
	for _, bad := range []string{
		strings.Replace(data, `,"targetStoreId":null`, "", 1),
		strings.Replace(data, `"schemaVersion":1`, `"schemaVersion":9`, 1),
		strings.Replace(data, `"artifacts":[]`, `"artifacts":null`, 1),
		data + data,
	} {
		if err := os.WriteFile(path, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Read(path); err == nil {
			t.Error("accepted invalid work file")
		}
	}
}

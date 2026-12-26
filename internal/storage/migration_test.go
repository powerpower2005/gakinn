package storage

import (
	"errors"
	"os"
	"testing"

	"github.com/powerpower2005/gakinn/internal/fsutil"
	"github.com/powerpower2005/gakinn/internal/record"
)

func TestLegacyUpgrade(t *testing.T) {
	for _, damaged := range []bool{true, false} {
		d := Target{Dir: t.TempDir(), Type: "file"}
		id, _, e := Context(d, "client")
		if e != nil {
			t.Fatal(e)
		}
		if e = Publish(d, "revision", id, sample(1, id)); e != nil {
			t.Fatal(e)
		}
		m, e := Info(d, false, false)
		if e != nil {
			t.Fatal(e)
		}
		dir := join(d.Dir, "generations", m.Op)
		m.Version = 1
		m.Seal = ""
		if e = fsutil.WriteJSON(join(dir, "meta.json"), m); e != nil {
			t.Fatal(e)
		}
		if e = os.Remove(join(dir, manifestFile)); e != nil {
			t.Fatal(e)
		}
		if e = os.RemoveAll(join(dir, "checksums")); e != nil {
			t.Fatal(e)
		}
		if damaged {
			if e = os.Remove(join(dir, body("client", "v1"))); e != nil {
				t.Fatal(e)
			}
		}
		for _, preview := range []bool{true, false} {
			d.Preview = preview
			e = Publish(d, "revision", id, sample(2, id))
			if damaged {
				if !errors.Is(e, record.Recovery) {
					t.Fatal(e)
				}
				continue
			}
			if e != nil {
				t.Fatal(e)
			}
			current, err := Info(d, false, false)
			if err != nil || current.StoreID != id || preview != (current.Version == 1) {
				t.Fatal(current, err)
			}
			if _, err = Get(d, "client", "v1"); err != nil {
				t.Fatal(err)
			}
		}
	}
}

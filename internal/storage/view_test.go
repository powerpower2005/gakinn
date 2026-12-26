package storage

import (
	"errors"
	"os/exec"
	"testing"

	"github.com/powerpower2005/gakinn/internal/record"
)

func TestResumePinnedHead(t *testing.T) {
	d := Target{Type: "git", Remote: t.TempDir(), Recovery: t.TempDir()}
	if e := exec.Command("git", "init", "--bare", d.Remote).Run(); e != nil {
		t.Fatal(e)
	}
	m, e := Info(d, false, true)
	if e != nil {
		t.Fatal(e)
	}
	if e = Publish(d, "revision", m.StoreID, sample(1, m.StoreID)); e != nil {
		t.Fatal(e)
	}
	var head string
	if e = WithView(d, "", func(v View) error { head = v.Head; return nil }); e != nil {
		t.Fatal(e)
	}
	if _, _, e = Allocate(d, "other", "project", "main", "1", ""); e != nil {
		t.Fatal(e)
	}
	if e = WithView(d, head, func(v View) error {
		changed, err := v.Changed(head, "build", "client")
		if err != nil || changed {
			t.Error(changed, err)
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	if e = Publish(d, "revision", m.StoreID, sample(2, m.StoreID)); e != nil {
		t.Fatal(e)
	}
	if e = WithView(d, head, func(tip View) error {
		if e := tip.At("--bad", func(View) error { return nil }); !errors.Is(e, record.Recovery) {
			t.Error(e)
		}
		changed, err := tip.Changed(head, "build", "client")
		if err != nil || !changed {
			t.Error(changed, err)
		}
		return tip.At(head, func(old View) error {
			rows, e := old.Rows("build", "client")
			if e != nil || len(rows) != 1 || !rows[0].Latest || rows[0].Version != "v1" {
				t.Error(rows, e)
			}
			delta, e := tip.RowsAfter("build", "client", 1)
			if e != nil || len(delta) != 1 || delta[0].Sequence != 2 {
				t.Error(delta, e)
			}
			rows, e = tip.Rows("build", "client")
			if e != nil || len(rows) != 2 || rows[0].Version != "v2" {
				t.Error(rows, e)
			}
			return nil
		})
	}); e != nil {
		t.Fatal(e)
	}
}

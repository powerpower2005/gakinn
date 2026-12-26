package controller

import (
	"testing"
	"time"

	"github.com/powerpower2005/gakinn/internal/storage"
)

func TestHistory(t *testing.T) {
	c, e := Read("../../examples/controller.yaml")
	if e != nil {
		t.Fatal(e)
	}
	if c.Sync.Cleanup.Enabled || c.Sync.Full != 24*time.Hour {
		t.Fatal(c)
	}
	now := time.Now().UTC()
	rows := []storage.Row{{Version: "42", Sequence: 3, Published: now}, {Version: "43", Sequence: 2, Latest: true, Published: now.Add(-25 * time.Hour)}, {Version: "41", Sequence: 1, Published: now.Add(-72 * time.Hour)}}
	for _, h := range []History{{Mode: "latest", Limit: 1}, {Mode: "period", Days: 1}, {Mode: "since", From: now}} {
		out, e := h.selectRows(rows, []string{"41", "42"}, now)
		if e != nil || len(out) != 3 {
			t.Fatal(out, e)
		}
		off := false
		h.Preserve = &off
		out, e = h.selectRows(rows, nil, now)
		if e != nil || len(out) != 1 || out[0].Version != "42" {
			t.Fatal(out, e)
		}
	}
	c.Sync.History.Days = 1
	if c.validate() == nil {
		t.Fatal("mixed history filters")
	}
}

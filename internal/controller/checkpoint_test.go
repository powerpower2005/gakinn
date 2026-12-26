package controller

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/powerpower2005/gakinn/internal/storage"
)

func TestLiveCleanupConfig(t *testing.T) {
	cfg, e := Read("../../examples/controller.yaml")
	if e != nil {
		t.Fatal(e)
	}
	cfg.Sync.Cleanup.Enabled = true
	current := cfg
	runner := Runner{Config: cfg, Reload: func() (Config, error) { return current, nil }}
	if e = runner.checkConfig(); e != nil {
		t.Fatal(e)
	}
	current.Sync.Pinned.Products = map[string][]string{"payment": {"v9"}}
	if runner.checkConfig() == nil {
		t.Fatal("pin update ignored")
	}
	current = cfg
	current.Sync.Cleanup.Enabled = false
	if runner.checkConfig() == nil {
		t.Fatal("disabled cleanup ignored")
	}
	runner.Reload = func() (Config, error) { return Config{}, errors.New("not readable") }
	if runner.checkConfig() == nil {
		t.Fatal("unverified config accepted")
	}
}
func TestCompressFailures(t *testing.T) {
	p := progress{Pending: map[string]failure{}}
	var rows []storage.Row
	for i := 1; i <= 1800; i++ {
		id := fmt.Sprint(i)
		rows = append(rows, storage.Row{Version: id, Sequence: uint64(i)})
		if i != 201 {
			p.Pending[id] = failure{Reason: strings.Repeat("x", 80)}
		}
	}
	p.compact(rows)
	if len(p.Pending) != 0 || p.Rescan || len(p.Ranges) != 2 || inRanges(p.Ranges, 201) || !inRanges(p.Ranges, 202) || !inRanges(p.Ranges, 1800) {
		t.Fatal(p.Ranges)
	}
}

package app

import (
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ops/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestRestoreRequiresSameReceiptAndOwner(t *testing.T) {
	actor := access.Subject{Member: "original", Space: "space"}
	after := strings.Repeat("a", 64)
	d := api.OpsDefinition{RestoreRun: "original-run", Name: "restore", Kind: "write", Path: "app.conf", Nodes: []string{"one"}, Batches: []int{1}, Threshold: 1, Baseline: after}
	live := snapshot{Actor: actor, Change: api.OpsChange{Action: "run", Definition: d}}
	prior := d
	prior.RestoreRun = ""
	old := run{Frozen: snapshot{Actor: actor, Change: api.OpsChange{Definition: prior}}, Summary: api.OpsSummary{OpsRef: api.OpsRef{ID: d.RestoreRun}, Status: "success"}, Results: []api.OpsResult{{Node: "one", Status: "success", Backup: true, Changed: true, Before: "missing", After: after}}}
	if got, err := restoreDigest(old, live, "one"); err != nil || got != "missing" || !domain.Valid(d, nil, false, time.Now()) {
		t.Fatal(got, err)
	}
	for _, change := range []func(*snapshot){
		func(s *snapshot) { s.Actor.Member = "other" },
		func(s *snapshot) { s.Config = "changed" },
		func(s *snapshot) { s.Change.Definition.Path = "other" },
		func(s *snapshot) { s.Change.Definition.RestoreRun = "other" },
		func(s *snapshot) { s.Change.Definition.Baseline = strings.Repeat("b", 64) },
	} {
		copy := live
		change(&copy)
		if _, err := restoreDigest(old, copy, "one"); err == nil {
			t.Fatal("accepted unrelated write")
		}
	}
	old.Results[0].Backup = false
	if _, err := restoreDigest(old, live, "one"); err == nil {
		t.Fatal("no backup")
	}
	for _, change := range []func(*api.OpsDefinition){
		func(d *api.OpsDefinition) { d.Content = "new" },
		func(d *api.OpsDefinition) { d.SnapshotID = "group" },
		func(d *api.OpsDefinition) { d.Baseline = "" },
		func(d *api.OpsDefinition) { d.Nodes = []string{"one", "two"}; d.Batches = []int{2} },
		func(d *api.OpsDefinition) { d.Cron = "0 0 * * *"; d.Missed = "skip"; d.Zone = "UTC" },
	} {
		copy := d
		change(&copy)
		if domain.Valid(copy, nil, false, time.Now()) {
			t.Fatal("accepted unsafe restore definition")
		}
	}
}

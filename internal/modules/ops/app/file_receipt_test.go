package app

import (
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ops/domain/constraints"
)

func TestWriteReceiptIncludesActualContentAndVersion(t *testing.T) {
	d := api.OpsDefinition{Kind: "write", Content: "updated"}
	t1 := api.OpsTarget{Before: "missing"}
	result := api.OpsResult{Before: "missing", After: constraints.FileDigest(d.Content), Changed: true}
	if !writeReceipt(d, t1, result, false) || writeReceipt(d, t1, result, true) {
		t.Fatal("creation")
	}
	for _, alter := range []func(*api.OpsResult){
		func(v *api.OpsResult) { v.After = constraints.FileDigest("other") },
		func(v *api.OpsResult) { v.Before = constraints.FileDigest("later") },
		func(v *api.OpsResult) { v.Changed = false },
		func(v *api.OpsResult) { v.Exit = -1 },
	} {
		forged := result
		alter(&forged)
		if writeReceipt(d, t1, forged, false) {
			t.Fatal("accepted mismatched write")
		}
	}
	t1.Before = result.After
	result.Before, result.Changed = result.After, false
	if !writeReceipt(d, t1, result, false) || !writeReceipt(d, t1, result, true) {
		t.Fatal("unchanged")
	}
	d.Baseline = constraints.FileDigest("other")
	if writeReceipt(d, t1, result, true) {
		t.Fatal("ignored supplied baseline")
	}
}

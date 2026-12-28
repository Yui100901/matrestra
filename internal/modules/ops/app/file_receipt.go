package app

import (
	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ops/domain/constraints"
)

// A successful write must describe the reviewed bytes, including a no-op.
// During preflight After still describes the untouched file.
func writeReceipt(d api.OpsDefinition, target api.OpsTarget, v api.OpsResult, check bool) bool {
	if v.Exit != 0 || v.Before != "missing" && !constraints.ValidDigest(v.Before) ||
		d.Baseline != "" && d.Baseline != v.Before || !check && target.Before != v.Before {
		return false
	}
	next := constraints.FileDigest(d.Content)
	if d.RestoreRun != "" {
		next = target.RestoreDigest
		if next != "missing" && !constraints.ValidDigest(next) || next == v.Before {
			return false
		}
	}
	if v.Changed != (next != v.Before) {
		return false
	}
	if check {
		return v.After == v.Before && !v.Backup
	}
	return v.After == next
}

package host

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	op "github.com/Yui100901/matrestra/internal/modules/ops/app"
	"github.com/Yui100901/matrestra/internal/modules/ops/domain/constraints"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestOpsRestoreBindsWriteReceiptThroughApply(t *testing.T) {
	r := operations(t)
	before, after := strings.Repeat("a", 64), constraints.FileDigest("updated")
	revision := before
	var backup string
	r.svc.Invoke = func(ctx context.Context, c op.Call, guard op.Guard) (api.OpsResult, error) {
		if err := r.db.Write(ctx, guard); err != nil {
			return api.OpsResult{}, err
		}
		out := api.OpsResult{Status: "success", Before: revision, After: revision, Changed: true}
		restore := c.Definition.RestoreRun != ""
		if restore && (c.Definition.RestoreRun != backup || c.RestoreDigest != before || revision != after) {
			return api.OpsResult{Status: "blocked", Exit: -1}, nil
		}
		if c.Check {
			return out, nil
		}
		if c.Before != revision || c.RunID == "" {
			return api.OpsResult{}, errors.New("missing pinned revision or run")
		}
		if restore {
			revision = before
		} else {
			backup = c.RunID
			revision = after
			out.Backup = true
		}
		out.After = revision
		return out, nil
	}
	d := api.OpsDefinition{Kind: "write", Name: "write", Path: "app.conf", Content: "updated", Nodes: []string{"one"}, Batches: []int{1}, Threshold: 1}
	id := applyOps(t, r.svc, r.actor, api.OpsChange{Action: "run", Definition: d}).RunID
	out := r.cycle(t, id)
	if !out.Results[0].Backup || backup != id || out.Results[0].Before != before || out.Results[0].After != after {
		t.Fatal("write receipt", out.Results)
	}
	d.Content, d.RestoreRun, d.Baseline = "", id, after
	undo := api.OpsChange{Action: "run", Definition: d}
	if _, err := r.svc.Preview(r.actor, api.OpsChange{Action: "save", Definition: d}); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("saved undo", err)
	}
	revision = strings.Repeat("c", 64)
	if _, err := r.svc.Preview(r.actor, undo); !errors.Is(err, access.ErrConflict) {
		t.Fatal("accepted later edit", err)
	}
	revision = after
	r.version++
	if _, err := r.svc.Preview(r.actor, undo); !errors.Is(err, access.ErrConflict) {
		t.Fatal("accepted credential change", err)
	}
	r.version--
	receipt := applyOps(t, r.svc, r.actor, undo)
	out = r.cycle(t, receipt.RunID)
	if len(out.FileActions) != 1 || out.FileActions[0].Mode != "reload" {
		t.Fatal("missing post-restore command draft", out.FileActions)
	}
	if out.Summary.Status != "success" || out.Results[0].Backup || out.Targets[0].RestoreDigest != before || out.Results[0].After != before || revision != before {
		t.Fatal("restore receipt", out.Results, out.Targets)
	}
}

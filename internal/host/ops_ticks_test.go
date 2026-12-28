package host

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/Yui100901/matrestra/api"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestOpsTickHistoryAndRevisionScope(t *testing.T) {
	r := operations(t)
	old := r.pauseSchedule(t)
	for range 21 {
		r.advanceSchedule(t)
	}
	d := r.plan(t)
	q := api.OpsTickQuery{Plan: d.OpsRef}
	page, err := r.svc.PlanTicks(r.actor, q)
	if err != nil || !page.More || len(page.Items) != 20 {
		t.Fatal("first page", len(page.Items), err)
	}
	for i, tick := range page.Items {
		if tick.Status != "overlap" || tick.RunID != "" || tick.Revision != d.Revision || i > 0 && tick.Due >= page.Items[i-1].Due {
			t.Fatal("unexpected overlap", i, tick)
		}
	}
	q.Before = page.Items[19].Due
	last, err := r.svc.PlanTicks(r.actor, q)
	if err != nil || last.More || len(last.Items) != 2 || last.Items[1].RunID != old.Run.ID || last.Items[0].Due >= q.Before {
		t.Fatal("last page", last, err)
	}
	_, peer, _ := r.operator(t, "schedule-peer", "ops.read")
	if rows, err := r.svc.PlanTicks(peer, q); !errors.Is(err, access.ErrDenied) || len(rows.Items) != 0 {
		t.Fatal("another member's ticks", err)
	}
	if _, err := r.svc.PlanTicks(r.actor, api.OpsTickQuery{Plan: d.OpsRef, Before: -1}); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("negative cursor", err)
	}
	if err := r.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "UPDATE ops_ticks SET plan_revision=0 WHERE plan_id=? AND due<?", d.ID, q.Before)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	legacy, err := r.svc.PlanTicks(r.actor, q)
	if err != nil || len(legacy.Items) != 1 || legacy.Items[0].RunID != old.Run.ID {
		t.Fatal("legacy rows without verifiable scope", err)
	}
	d.Name, d.Nodes, d.Batches = "改版后", []string{"z"}, []int{1}
	applyOps(t, r.svc, r.actor, api.OpsChange{Action: "save", Definition: d})
	if _, err := r.svc.PlanTicks(r.actor, q); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale revision", err)
	}
	me, err := r.s.Me(r.actor)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.s.Withdraw(r.admin, withdraw(r.binding)); err != nil {
		t.Fatal(err)
	}
	r.bind(t, me.Member, r.create(t, "new-scope", "ops.read"), nodes.Scope(api.Node{ID: "z", Kind: "server"}))
	overview, err := r.svc.List(r.actor)
	if err != nil || len(overview.Plans) != 1 || len(overview.Ticks) != 0 {
		t.Fatal("inaccessible historical targets", err)
	}
	denied, err := r.svc.PlanTicks(r.actor, api.OpsTickQuery{Plan: overview.Plans[0].Definition.OpsRef})
	if err != nil || len(denied.Items) != 0 || denied.More {
		t.Fatal("old link leaked after grant change", denied, err)
	}
}

//go:build iot || rooms || complete

package host

import (
	"errors"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// A caller recovering a lost apply response has the original choice, not
// necessarily a recent group view. No worker runs between these requests.
func TestBatchPilotRecoverLostApply(t *testing.T) {
	b := batchFixture(t, 2, false, false)
	_, observer, _ := b.operator(t, "observer", "nodes.read", "actions.read", "actions.reconcile", "batches.read")
	b.request.BatchSize = 1
	b.request.FailureLimit = 2
	input := b.choice(t, b.preview(t))
	run, err := b.svc.Apply(b.actor, input)
	if err != nil {
		t.Fatal(err)
	}
	first, next := run.Items[0], run.Items[1]
	cmd := b.pull(t, first, true)
	b.restart(t)
	b.advance(31 * time.Second)
	recoverView := func() api.Batch {
		t.Helper()
		view, err := b.svc.Apply(b.actor, input)
		if err != nil || view.Summary.ID != run.Summary.ID || view.Summary.CurrentWave != 1 || view.Items[1].State != "waiting" {
			t.Fatal("retry released another wave", err)
		}
		b.pull(t, first, false)
		b.pull(t, next, false)
		return view
	}
	got := recoverView()
	if item := got.Items[0]; item.OperationID != cmd.OperationID || item.State != "unknown" || item.Attempts != 1 || item.FinishedAt == 0 {
		t.Error("lost response after restart", item.State, item.Attempts, item.FinishedAt)
	}
	expired := b.get(t, run.Summary.ID)
	b.advance(time.Second)
	b.result(t, cmd, "succeeded")
	s := controls(t, b.roleLab)
	check := api.ActionCheck{ID: cmd.OperationID, Finding: "executed"}
	ticket, err := s.ReviewCheck(observer, check)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CheckResult(observer, api.ApplyCheck{ID: check.ID, Finding: check.Finding, Token: ticket.Token}); err != nil {
		t.Fatal(err)
	}
	got = recoverView()
	if item := got.Items[0]; got.Summary.Reconciled != 1 || item.Finding != check.Finding || item.LateOutcome != "succeeded" ||
		item.State != "unknown" || item.Attempts != 1 || item.FinishedAt != expired.Items[0].FinishedAt || item.LateAt <= item.FinishedAt {
		t.Error("stale evidence after retry", got.Summary.Reconciled, item.Finding, item.LateOutcome, item.State, item.Attempts)
	}
	if err := b.s.Withdraw(b.admin, withdraw(b.grant)); err != nil {
		t.Fatal(err)
	}
	if _, err := b.svc.Apply(b.actor, input); !errors.Is(err, access.ErrDenied) {
		t.Fatal("revoked actor recovered the run", err)
	}
	b.tick(t)
	b.pull(t, next, false)
	final := b.get(t, run.Summary.ID)
	if final.Summary.Reason != "revoked" || final.Summary.Reconciled != 1 || final.Items[1].Attempts != 0 || final.Items[1].State != "skipped" {
		t.Fatal("changed after revocation", final.Summary.Reason, final.Summary.Reconciled, final.Items[1].State)
	}
	t.Logf("lost response: timeout=%d late=%s reconciled=%d next wave attempts=%d", got.Summary.Counts.Unknown, got.Items[0].LateOutcome, got.Summary.Reconciled, final.Items[1].Attempts)
}

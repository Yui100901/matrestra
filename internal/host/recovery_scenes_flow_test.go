//go:build flows || rooms || complete

package host

import (
	"testing"
	"time"
)

// The graph itself is still waiting at snapshot time. Its cancellation on
// the copy says nothing about whether the original coordinator completed.
func TestRecoverySnapshotSceneWaitingWithoutDevices(t *testing.T) {
	h, op := pureFlow(t)
	g := h.waitOperation(t, "5", "API")
	op.GraphID, op.GraphVersion, op.Entry, op.Inputs, op.Outputs = g.ID, g.Version, "entry", nil, nil
	h.publish(t, op)
	in := callScene(op, "{}")
	run := h.run(t, in, "running")
	if run.Calls[0].State != "computing" || run.Calls[0].RunID == "" {
		t.Fatal("missing waiting graph")
	}
	restore := recoverySnapshot(t, h.lab)
	h.now = h.now.Add(6 * time.Second)
	h.cycle(t)
	h.result(t, run.ID, "success")

	r := restore()
	report, err := r.bus.Report(t.Context())
	if err != nil || !report.Frozen || len(report.Pending) != 1 || report.Pending[0].Kind != "job" || report.Pending[0].Module != "engine" {
		t.Fatal("expected the outstanding graph wait", report.Pending, err)
	}
	// Explicitly abandon the copy's timer before allowing resume.
	if err := r.bus.Reconcile(t.Context(), report.Pending[0], false); err != nil {
		t.Fatal(err)
	}
	resumeRecovered(t, r)
	attachRecovered(t, h.roleLab, r)
	h.ctx = mustLogin(t, h.s, "east", "designer", operatorProof().Password)
	h.ops = sceneService(h.runtime(), startup{})
	h.cycle(t)
	got := h.run(t, in, "unknown")
	if got.ID != run.ID || got.Reason != "restored" || got.Calls[0].State != "unknown" || got.Calls[0].RunID != run.Calls[0].RunID {
		t.Fatal("snapshot attributed graph cancellation to the original call")
	}
	// Only a distinct request can start new work after release of the slot.
	if next := h.run(t, callScene(op, "{}"), "running"); next.ID == run.ID || next.Calls[0].RunID == run.Calls[0].RunID {
		t.Fatal("new request reused historical run")
	}
}

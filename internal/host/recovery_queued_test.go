//go:build complete

package host

import (
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/actions"
	"github.com/Yui100901/matrestra/internal/modules/engine"
	graphs "github.com/Yui100901/matrestra/internal/modules/engine/app"
	"github.com/Yui100901/matrestra/internal/modules/notes"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

// "Queued" only describes the time of the snapshot. The source can still
// send and complete an operation after the snapshot has been taken.
func TestRecoverySnapshotQueuedEffects(t *testing.T) {
	for _, step := range []string{"confirmed", "abandoned"} {
		t.Run("graph/"+step, func(t *testing.T) {
			h := featureFixture(t, engine.Bundle, notes.Bundle)
			actor, _ := runner(t, h)
			action := &sampleAction{}
			graph := func() *graphs.Service {
				t.Helper()
				spec := api.StepSpec{Provider: "notes", Type: "notes.echo", Title: "演练", Version: 1, Recovery: "query", Timeout: 5}
				g, err := graphs.WithProviders(h.runtime(), graphs.Provider{Spec: spec, Handler: action})
				if err != nil {
					t.Fatal(err)
				}
				return g
			}
			g := graph()
			draft := graphSequence(api.GraphNode{ID: "device", Type: "notes.echo", Version: 1})
			run, err := g.Start(actor, api.StartGraph{GraphRef: publishGraph(t, g, actor, draft), Entry: "entry", Key: "send"})
			if err != nil {
				t.Fatal(err)
			}
			restore := recoverySnapshot(t, h.lab)
			confirmed := step == "confirmed"
			if confirmed {
				w := work.NewWorker(h.bus)
				g.Register(w)
				w.Cycle(t.Context())
				if action.send != 1 {
					t.Fatal("expected one send from source")
				}
			}
			r := restore()
			report, err := r.bus.Report(t.Context())
			if err != nil || len(report.Pending) != 1 || report.Pending[0].State != "queued" || confirmed && report.Pending[0].ID != action.original {
				t.Fatal("queued graph", err)
			}
			if err := r.bus.Reconcile(t.Context(), report.Pending[0], confirmed); err != nil {
				t.Fatal(err)
			}
			resumeRecovered(t, r)
			attachRecovered(t, h, r)
			actor = mustLogin(t, h.s, "east", "runner", operatorProof().Password)
			g = graph()
			got, err := g.Progress(actor, api.RunRef{ID: run.ID})
			if !confirmed {
				if err != nil || got.Run.Status != "cancelled" || got.CanAbandon || action.send != 0 {
					t.Fatal("unsent attempt", got.Run.Status, err)
				}
				return
			}
			if err != nil || got.Run.Status != "review" || len(got.Attempts) != 1 || !got.Attempts[0].Checked || !got.CanAbandon || action.send != 1 {
				t.Fatal("checked send recorded as unsent", got.Run.Status, err)
			}
		})
	}
	t.Run("device", func(t *testing.T) {
		h := sensorFixture(t, actions.Bundle)
		s := controls(t, h.roleLab)
		_, actor, _ := h.operator(t, "lighting", "actions.read", "actions.run", "actions.reconcile")
		op := submitAction(t, s, actor, dim(h.node))
		restore := recoverySnapshot(t, h.lab)
		cmd := poll(t, h, op.ID)
		if result, err := h.client.ReportResult(t.Context(), success(cmd)); err != nil || result.State != "succeeded" {
			t.Fatal("source execution", err)
		}
		h.stop()
		r := restore()
		resumeRecovered(t, r)
		attachRecovered(t, h.roleLab, r)
		s = controls(t, h.roleLab)
		actor = mustLogin(t, h.s, "east", "lighting", operatorProof().Password)
		got, err := s.Get(actor, api.ActionRef{ID: op.ID})
		if err != nil || got.State != "unknown" || got.Reason != "restored" || got.Attempts != 0 || got.SentAt != 0 {
			t.Fatalf("unproven device outcome: %s (%s), err=%v", got.State, got.Reason, err)
		}
		tasks, err := s.Tasks(actor, api.TaskQuery{State: "pending"})
		if err != nil || len(tasks.Items) != 1 || tasks.Items[0].ID != op.ID {
			t.Fatal("no device review", err)
		}
	})
	t.Run("deployment", func(t *testing.T) {
		ctx := t.Context()
		h := newTransfers(t, "test")
		ref := h.enqueue(t)
		restore := recoverySnapshot(t, h.lab)
		h.worker.Cycle(ctx)
		expected := h.state
		if h.switches != 1 || h.sends != 1 || expected.Slot != ref.ID {
			t.Fatal("source activation")
		}
		r := restore()
		report, err := r.bus.Report(ctx)
		if err != nil || len(report.Pending) != 1 || report.Pending[0].State != "queued" {
			t.Fatal("queue", err)
		}
		if err := r.bus.Reconcile(ctx, report.Pending[0], true); err != nil {
			t.Fatal(err)
		}
		resumeRecovered(t, r)
		attachRecovered(t, h.roleLab, r)
		h.svc.Runtime = h.runtime()
		h.actor = mustLogin(t, h.s, "east", "integrator", operatorProof().Password)
		check := func(want string) {
			t.Helper()
			proof, err := h.svc.ReviewReconcile(h.actor, api.DeployReview{Ref: ref})
			if err != nil {
				t.Fatal(err)
			}
			got, err := h.svc.Reconcile(h.actor, api.DeployApply{Ref: ref, Token: proof.Token})
			if err != nil || got.Status != want || h.sends != 1 || h.switches != 1 || want == "success" && got.After != expected {
				t.Fatalf("external activation: %s (%s), want %s, err=%v", got.Status, got.Reason, want, err)
			}
		}
		h.state.Digest = "different"
		check("review")
		h.state = expected
		check("success")
	})
}

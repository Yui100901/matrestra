package host

import (
	"errors"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

// The data directory is old, but the host is not. A saved "pending" target
// might already have been reached after the backup. No implicit retries.
func TestRecoverySnapshotOps(t *testing.T) {
	ctx := t.Context()
	for _, mode := range []string{"plan", "queued", "partial", "retry"} {
		t.Run(mode, func(t *testing.T) {
			r := operations(t)
			d := sampleOps()
			d.Nodes, d.Batches = []string{"a", "b"}, []int{1, 1}
			var id string
			if mode == "plan" {
				d.Cron, d.Zone, d.Missed = "@every 37s", "Asia/Shanghai", "once"
				id = applyOps(t, r.svc, r.actor, api.OpsChange{Action: "save", Definition: d}).PlanID
				r.worker.Cycle(ctx)
			} else {
				id = applyOps(t, r.svc, r.actor, api.OpsChange{Action: "run", Definition: d}).RunID
				if mode == "partial" || mode == "retry" {
					r.fail = "a"
					before := r.cycle(t, id)
					if before.Summary.Status != "paused" || len(r.calls) != 1 {
						t.Fatal("first batch did not pause")
					}
					r.fail = ""
					if mode == "retry" {
						applyOps(t, r.svc, r.actor, api.OpsChange{Action: "retry", Run: before.Summary.OpsRef})
					}
				}
			}
			restore := recoverySnapshot(t, r.lab)
			if mode == "partial" {
				before, err := r.svc.Detail(r.actor, api.OpsRef{ID: id})
				if err != nil {
					t.Fatal(err)
				}
				applyOps(t, r.svc, r.actor, api.OpsChange{Action: "resume", Run: before.Summary.OpsRef})
			}
			if mode == "plan" {
				r.now = r.now.Add(38 * time.Second)
			}
			for range 6 {
				r.worker.Cycle(ctx)
			}
			issued := len(r.calls)
			if issued != 2 {
				t.Fatalf("source issued %d calls", issued)
			}
			copy := restore()
			report, err := copy.bus.Report(ctx)
			if err != nil {
				t.Fatal(err)
			}
			for _, p := range report.Pending {
				if p.Kind != "job" {
					t.Fatal("unexpected recovery item", p.Kind)
				}
				if err := copy.bus.Reconcile(ctx, p, true); err != nil {
					t.Fatal(err)
				}
			}
			resumeRecovered(t, copy)
			attachRecovered(t, r.roleLab, copy)
			r.svc.Runtime = r.runtime()
			r.actor = mustLogin(t, r.s, "east", "operator", operatorProof().Password)
			r.worker = work.NewWorker(r.bus)
			r.svc.Register(r.worker)
			r.worker.Cycle(ctx)
			r.now = r.now.Add(111 * time.Second)
			for range 6 {
				r.worker.Cycle(ctx)
			}
			if len(r.calls) != issued {
				t.Fatal("historical operation repeated", mode, len(r.calls)-issued)
			}
			if mode == "plan" {
				page, err := r.svc.List(r.actor)
				if err != nil || len(page.Runs) != 0 || len(page.Ticks) != 0 || len(page.Plans) != 1 || page.Plans[0].NextAt != 0 || page.Plans[0].Definition.Cron != d.Cron {
					t.Fatal("old plan still scheduled or lost", err)
				}
				saved := page.Plans[0].Definition
				if saved.ID != id {
					t.Fatal("plan replaced")
				}
				applyOps(t, r.svc, r.actor, api.OpsChange{Action: "save", Definition: saved})
				r.now = r.now.Add(37 * time.Second)
				for range 6 {
					r.worker.Cycle(ctx)
				}
				if len(r.calls) != issued+2 {
					t.Fatal("explicitly reviewed schedule did not run")
				}
				return
			}
			got, err := r.svc.Detail(r.actor, api.OpsRef{ID: id})
			if err != nil || got.Summary.Status != "review" || got.Summary.Unconfirmed == 0 || got.Summary.Pending != 0 {
				t.Fatal("saved receipt is not on hold", got.Summary.Status, err)
			}
			for _, action := range []string{"resume", "retry"} {
				_, err := r.svc.Preview(r.actor, api.OpsChange{Action: action, Run: got.Summary.OpsRef})
				if !errors.Is(err, access.ErrConflict) {
					t.Fatal("unexpected continuation", action, err)
				}
			}
			for _, v := range got.Results {
				if mode == "partial" && v.Node == "a" {
					if v.Status != "failed" || v.Attempt != 1 || v.Retryable {
						t.Fatal("lost known failure or allowed old retry")
					}
					continue
				}
				if v.Status != "unknown" || v.Retryable {
					t.Fatal("incorrect history", mode, v.Node, v.Status)
				}
				applyOps(t, r.svc, r.actor, api.OpsChange{Action: "resolve", Run: got.Summary.OpsRef, Node: v.Node, Outcome: "success", Evidence: "ticket-" + v.Node})
				got = r.cycle(t, id)
			}
			if got.Summary.Unconfirmed != 0 || got.Summary.Pending != 0 || len(r.calls) != issued {
				t.Fatal("resolution did not stay local", mode, got.Summary.Status)
			}
		})
	}
}

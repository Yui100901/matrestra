package host

import (
	"context"
	"database/sql"
	"testing"

	"github.com/Yui100901/matrestra/internal/modules/delivery"
	relay "github.com/Yui100901/matrestra/internal/modules/delivery/runner"
	sshexec "github.com/Yui100901/matrestra/internal/platform/remote"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func TestSpaceLifecycleDeployInterrupt(t *testing.T) {
	for _, phase := range []string{"stage", "activate"} {
		t.Run(phase, func(t *testing.T) {
			h := newTransfers(t, "test")
			h.worker.OnError = func(err error) { t.Fatal(err) }
			h.svc.Transfer = func(s sshexec.Session, v relay.Transfer) (relay.Receipt, error) {
				receipt, err := h.remote(s, v)
				if v.Action == phase {
					if stop := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
						if err := delivery.Bundle.Space.Pause(ctx, tx, h.space, h.bus.Now().UnixMilli()); err != nil {
							return err
						}
						return h.bus.SetSpaceState(ctx, tx, h.space, work.SpaceDraining)
					}); stop != nil {
						t.Fatal(stop)
					}
				}
				return receipt, err
			}
			ref := h.enqueue(t)
			h.worker.Cycle(t.Context())
			v, err := h.svc.InspectDeployment(h.actor, ref)
			if err != nil || h.sends != 1 ||
				phase == "stage" && (h.switches != 0 || v.Status != "failed" || v.Reason != "space_paused") ||
				phase == "activate" && (h.switches != 1 || v.Status != "success") {
				t.Fatal(v.Status, v.Reason, err, h.sends, h.switches)
			}
			if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
				if err := delivery.Bundle.Space.Resume(ctx, tx, h.space, h.bus.Now().UnixMilli()); err != nil {
					return err
				}
				return h.bus.SetSpaceState(ctx, tx, h.space, work.SpaceActive)
			}); err != nil {
				t.Fatal(err)
			}
			before := h.switches
			h.worker.Cycle(t.Context())
			if h.sends != 1 || h.switches != before {
				t.Fatal("replayed a physical deployment")
			}
		})
	}
}

func TestSpaceLifecycleExternalReportSchedule(t *testing.T) {
	h := externalFixture(t)
	job := h.createJob(t, 2)
	j := job.Job
	account, err := h.s.Me(h.actor)
	if err != nil {
		t.Fatal(err)
	}
	space := account.Space.ID
	h.tick(t, j.NextDue)
	if active := h.history(t, j); len(active.Cycles) != 1 || active.Cycles[0].State != "waiting" {
		t.Fatal(active.Cycles)
	}
	if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		now := h.bus.Now().UnixMilli()
		impact, err := delivery.Bundle.Space.Inspect(ctx, tx, space, now)
		if err != nil || impact.Plans != 1 {
			t.Fatalf("external plan %+v %v", impact, err)
		}
		if err := delivery.Bundle.Space.Pause(ctx, tx, space, now); err != nil {
			return err
		}
		return h.bus.SetSpaceState(ctx, tx, space, work.SpaceDraining)
	}); err != nil {
		t.Fatal(err)
	}
	h.tick(t, j.NextDue+300000)
	h.post(t, j.ID, job.Token, `{"result":"SUCCESS","runId":"during-pause"}`, 401)
	if stopped := h.history(t, j); len(stopped.Cycles) != 1 || stopped.Cycles[0].State != "paused" {
		t.Fatal(stopped.Cycles)
	}
	if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		if err := delivery.Bundle.Space.Resume(ctx, tx, space, h.bus.Now().UnixMilli()); err != nil {
			return err
		}
		return h.bus.SetSpaceState(ctx, tx, space, work.SpaceActive)
	}); err != nil {
		t.Fatal(err)
	}
	h.tick(t, j.NextDue+360000)
	active := h.history(t, j)
	if len(active.Cycles) != 2 || active.Cycles[0].State != "waiting" || active.Cycles[1].State != "paused" {
		t.Fatal(active.Cycles)
	}
	h.post(t, j.ID, job.Token, `{"result":"SUCCESS","runId":"after-resume"}`, 201)
}

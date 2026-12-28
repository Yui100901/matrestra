package host

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	op "github.com/Yui100901/matrestra/internal/modules/ops/app"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func (h *roleLab) scheduledSpace(t *testing.T) (api.Space, context.Context) {
	t.Helper()
	if err := h.s.InstallRoot(t.Context(), operatorProof().Password, true); err != nil {
		t.Fatal(err)
	}
	a, err := h.s.CreateSpace(h.admin, api.CreateSpace{Slug: "west", Name: "停写计划"})
	if err != nil {
		t.Fatal(err)
	}
	return a, mustLogin(t, h.s, a.Slug, "root", operatorProof().Password)
}

func TestSpaceLifecycleScheduleIsolationAndNoCatchup(t *testing.T) {
	h := operations(t)
	space, a := h.scheduledSpace(t)
	d := sampleOps()
	d.Cron, d.Zone, d.Missed = "@every 60s", "UTC", "once"
	d.Nodes, d.Batches = []string{"west"}, []int{1}
	applyOps(t, h.svc, a, api.OpsChange{Action: "save", Definition: d})
	d.Nodes = []string{"east"}
	applyOps(t, h.svc, h.actor, api.OpsChange{Action: "save", Definition: d})
	h.worker.Cycle(t.Context())
	paused := h.moveSpace(t, space.ID, "pause")
	if paused.Work.Plans != 1 || !paused.CanArchive {
		t.Fatal(paused)
	}
	h.now = h.now.Add(5 * time.Minute)
	for range 3 {
		h.worker.Cycle(t.Context())
	}
	if len(h.calls) != 1 || h.calls[0] != "east" {
		t.Fatalf("unexpected dispatch %v", h.calls)
	}
	h.moveSpace(t, space.ID, "resume")
	h.now = h.now.Add(2 * time.Second)
	for range 3 {
		h.worker.Cycle(t.Context())
	}
	if len(h.calls) != 1 {
		t.Fatalf("replayed catch-up slot %v", h.calls)
	}
	h.now = h.now.Add(time.Minute)
	for range 4 {
		h.worker.Cycle(t.Context())
	}
	if len(h.calls) != 3 || h.calls[1] == h.calls[2] {
		t.Fatal("did not resume next interval", h.calls)
	}
}

func TestSpaceLifecycleInFlightOpsReceipt(t *testing.T) {
	h := operations(t)
	space, a := h.scheduledSpace(t)
	started, finish, done := make(chan struct{}, 1), make(chan struct{}), make(chan struct{})
	original := h.svc.Invoke
	h.svc.Invoke = func(ctx context.Context, c op.Call, guard op.Guard) (api.OpsResult, error) {
		result, err := original(ctx, c, guard)
		if !c.Check {
			started <- struct{}{}
			select {
			case <-ctx.Done():
				return api.OpsResult{}, ctx.Err()
			case <-finish:
			}
		}
		return result, err
	}
	h.worker.Cycle(t.Context())
	receipt := applyOps(t, h.svc, a, api.OpsChange{Action: "run", Definition: sampleOps()})
	go func() { defer close(done); h.worker.Cycle(t.Context()) }()
	defer func() {
		select {
		case <-finish:
		default:
			close(finish)
		}
		<-done
	}()
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("dispatch did not start")
	}
	paused := h.moveSpace(t, space.ID, "pause")
	if paused.Work.Leased != 1 || paused.Work.Review < 1 || paused.CanArchive {
		t.Fatal(paused)
	}
	close(finish)
	<-done
	v := h.spaceStatus(t, space.ID)
	if v.Work.Leased != 0 || v.Work.Review != 0 || !v.CanArchive {
		t.Fatal("late receipt", v)
	}
	h.moveSpace(t, space.ID, "resume")
	for range 3 {
		h.worker.Cycle(t.Context())
	}
	if len(h.calls) != 1 {
		t.Fatalf("released next batch %v", h.calls)
	}
	out, err := h.svc.List(a)
	if err != nil || len(out.Runs) != 1 || out.Runs[0].ID != receipt.RunID || out.Runs[0].Status != "blocked" || out.Runs[0].Stopped != 4 {
		t.Fatal(out.Runs, err)
	}
}

func TestSpaceLifecycleGraphScheduleSkipsStoppedSlot(t *testing.T) {
	h := automationLab(t)
	space, a := h.scheduledSpace(t)
	east := h.operatorCtx
	graph := func(ctx context.Context) (api.GraphRef, api.GraphRule) {
		h.operatorCtx = ctx
		ref, v := h.draft(t, "CRON")
		v.Cron, v.Zone = "* * * * *", "UTC"
		return ref, h.enable(t, v)
	}
	wa, cron := graph(a)
	eb, _ := graph(east)
	w := work.NewWorker(h.bus)
	h.svc.Register(w)
	w.OnError = func(err error) { t.Error(err) }
	w.Cycle(t.Context())
	v := h.moveSpace(t, space.ID, "pause")
	if v.Work.Plans != 1 || !v.CanArchive {
		t.Fatal(v)
	}
	h.now = time.UnixMilli(cron.NextAt).Add(time.Second * 10)
	for range 5 {
		w.Cycle(t.Context())
	}
	if runs, err := h.svc.History(east, eb); err != nil || len(runs) != 1 {
		t.Fatal("other space", runs, err)
	}
	if _, err := h.svc.Start(a, api.StartGraph{}); !errors.Is(err, work.ErrUnavailable) {
		t.Fatal(err)
	}
	h.moveSpace(t, space.ID, "resume")
	h.now = h.now.Add(10 * time.Second)
	for range 5 {
		w.Cycle(t.Context())
	}
	if runs, err := h.svc.History(a, wa); err != nil || len(runs) != 0 {
		t.Fatal("replayed stopped slot", runs, err)
	}
	h.now = h.now.Add(time.Minute)
	for range 5 {
		w.Cycle(t.Context())
	}
	if runs, err := h.svc.History(a, wa); err != nil || len(runs) != 1 {
		t.Fatal("next live slot", runs, err)
	}
}

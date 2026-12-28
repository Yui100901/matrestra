package host

import (
	"errors"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine"
	graphs "github.com/Yui100901/matrestra/internal/modules/engine/app"
	"github.com/Yui100901/matrestra/internal/modules/notes"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func TestSpaceLifecycleGraphIndependentEvidence(t *testing.T) {
	h := featureFixture(t, engine.Bundle, notes.Bundle)
	space, ctx := h.scheduledSpace(t)
	action := &sampleAction{}
	spec := api.StepSpec{Provider: "notes", Type: "notes.echo", Title: "演练", Version: 1, Recovery: "query", Timeout: 5}
	s, err := graphs.WithProviders(h.runtime(), graphs.Provider{Spec: spec, Handler: action})
	if err != nil {
		t.Fatal(err)
	}
	d := graphSequence(api.GraphNode{ID: "device", Type: "notes.echo", Version: 1})
	run, err := s.Start(ctx, api.StartGraph{GraphRef: publishGraph(t, s, ctx, d), Entry: "entry", Key: "send"})
	if err != nil {
		t.Fatal(err)
	}
	ref := api.RunRef{ID: run.ID}
	worker := work.NewWorker(h.bus)
	s.Register(worker)
	handler := worker.Handlers[work.Route{Module: "engine", Name: "step"}]
	lease, err := h.bus.Claim(ctx, "worker", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	apply, err := handler(ctx, lease)
	if err != nil {
		t.Fatal(err)
	}
	if stopped := h.moveSpace(t, space.ID, "pause"); stopped.CanArchive || stopped.Work.Leased != 1 {
		t.Fatal(stopped)
	}
	if err = s.Abandon(ctx, ref); !errors.Is(err, access.ErrConflict) {
		t.Fatal("active lease", err)
	}
	if _, err := s.Version(ctx, api.GraphRef{ID: run.GraphID, Version: run.Version}); err != nil {
		t.Fatal("read suspended graph revision", err)
	}
	if err = h.bus.Finish(ctx, lease, apply); err != nil {
		t.Fatal(err)
	}
	current := func() api.RunDetail {
		result, err := s.Progress(ctx, ref)
		if err != nil || len(result.Attempts) != 1 || result.Attempts[0].Status != "review" {
			t.Fatal(result, err)
		}
		return result
	}
	if before := current(); before.Run.Status != "review" || before.CanAbandon || before.Attempts[0].Checked {
		t.Fatal(before)
	}
	item := work.Pending{Kind: "job", ID: lease.ID}
	if err = h.bus.Reconcile(ctx, item, false); !errors.Is(err, work.ErrReview) {
		t.Fatal("no evidence", err)
	}
	if err = s.Abandon(ctx, ref); !errors.Is(err, access.ErrConflict) {
		t.Fatal("unchecked result", err)
	}
	if err = h.bus.Reconcile(ctx, item, true); err != nil {
		t.Fatal(err)
	}
	if checked := current(); !checked.CanAbandon || !checked.Attempts[0].Checked || h.spaceStatus(t, space.ID).CanArchive {
		t.Fatal(checked)
	}
	if err = s.Abandon(h.admin, ref); err == nil {
		t.Fatal("cross-space closure")
	}
	if err = s.Abandon(ctx, ref); err != nil {
		t.Fatal(err)
	}
	if err = s.Abandon(ctx, ref); !errors.Is(err, access.ErrConflict) {
		t.Fatal("replay", err)
	}
	if closed := current(); closed.Run.Status != "cancelled" || !closed.Attempts[0].Checked || closed.CanAbandon {
		t.Fatal(closed)
	}
	h.moveSpace(t, space.ID, "archive")
	h.moveSpace(t, space.ID, "resume")
	worker.Cycle(t.Context())
	if action.send != 1 || action.lookup != 1 {
		t.Fatal(action.send, action.lookup)
	}
}

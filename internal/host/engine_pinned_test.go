package host

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func TestPinnedGraphAdmissionAndResult(t *testing.T) {
	h := automationLab(t)
	s, ctx := h.svc, h.operatorCtx
	original, _ := h.draft(t, "APP", "MANUAL")
	newer := api.SaveGraph{ID: original.ID, Revision: 1, Name: "新版计算", Draft: graphExample()}
	saved, err := s.Save(ctx, newer)
	if err != nil {
		t.Fatal(err)
	}
	newer.Revision = saved.Revision
	p, err := s.Preview(ctx, newer)
	if err != nil || p.Plan == nil {
		t.Fatal(err, p.Issues)
	}
	if _, err := s.Publish(ctx, api.PublishGraph{ID: original.ID, Revision: saved.Revision, Digest: p.Plan.Digest}); err != nil {
		t.Fatal(err)
	}
	inputs := []api.GraphValue{{Name: "n", Value: "1"}}
	if _, err := s.Start(ctx, api.StartGraph{GraphRef: original, Entry: "start", Key: "old", Inputs: inputs}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("manual old version", err)
	}
	binding := contract.Pinned{Invocation: "call1", Cause: "root1", Source: "APP", Graph: original, Entry: "start"}
	launch := func(b contract.Pinned) (api.GraphRun, error) {
		var out api.GraphRun
		err := s.Run(ctx, "engine.sample", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
			var err error
			out, err = s.StartPinned(ctx, tx, a, b, inputs)
			return err
		})
		return out, err
	}
	if _, err := launch(binding); !errors.Is(err, access.ErrDenied) {
		t.Fatal("no provider", err)
	}
	s.CheckPinned = func(_ context.Context, _ *sql.Tx, _ access.Subject, b contract.Pinned) error {
		if b != binding {
			return access.ErrDenied
		}
		return nil
	}
	run, err := launch(binding)
	if err != nil || run.Version != 1 || run.Source != "APP" || run.Status != "success" || run.Cause != binding.Cause {
		t.Fatal(run, err)
	}
	if again, err := launch(binding); err != nil || again.ID != run.ID {
		t.Fatal("replay", again, err)
	}
	other := binding
	other.Source = "MANUAL"
	if _, err := launch(other); !errors.Is(err, access.ErrDenied) {
		t.Fatal("wrong channel", err)
	}
	other = binding
	other.Invocation = "foreign"
	if err := s.Run(ctx, "engine.sample", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if _, err := s.PinnedStatus(ctx, tx, a, other, run.ID); !errors.Is(err, access.ErrDenied) {
			t.Fatal("foreign result", err)
		}
		result, err := s.PinnedStatus(ctx, tx, a, binding, run.ID)
		if err != nil || len(result.Ends) != 1 || result.Ends[0].Node != "end" || len(result.Ends[0].Values) != 1 || result.Ends[0].Values[0] != (api.GraphValue{Name: "positive", Value: "true"}) {
			t.Fatal(result, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := h.s.Withdraw(h.admin, withdraw(h.binding)); err != nil {
		t.Fatal(err)
	}
	if _, err := launch(binding); !errors.Is(err, access.ErrDenied) {
		t.Fatal("revoked", err)
	}
}

func TestPinnedGraphRechecksAtWakeAndRejectsNestedGraph(t *testing.T) {
	h := automationLab(t)
	s, ctx := h.svc, h.operatorCtx
	seconds := "5"
	wave := graphSequence(api.GraphNode{ID: "later", Type: "engine.wait", Version: 1, Inputs: []api.GraphInput{{Name: "seconds", Value: &seconds}}})
	wave.Nodes[0].Sources = []string{"RESOURCE_EVENT"}
	ref := publishGraph(t, s, ctx, wave)
	other := graphSequence(api.GraphNode{ID: "raw", Type: "engine.call", Version: 1, Inputs: []api.GraphInput{{Name: "graph", Value: &ref.ID}, {Name: "entry", Value: &wave.Nodes[0].ID}}})
	nested := publishGraph(t, s, ctx, other)
	bind := contract.Pinned{Invocation: "evt1", Cause: "cause1", Source: "RESOURCE_EVENT", Graph: ref, Entry: "entry"}
	var run api.GraphRun
	allowed := true
	s.CheckPinned = func(_ context.Context, _ *sql.Tx, _ access.Subject, b contract.Pinned) error {
		if !allowed || b != bind {
			return access.ErrDenied
		}
		return nil
	}
	if err := s.Run(ctx, "engine.sample", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if _, _, err := s.PinnedPlan(ctx, tx, a, nested); !errors.Is(err, access.ErrDenied) {
			t.Fatal("arbitrary graph call", err)
		}
		var err error
		run, err = s.StartPinned(ctx, tx, a, bind, nil)
		return err
	}); err != nil || run.Status != "running" {
		t.Fatal(run, err)
	}
	allowed = false
	h.now = h.now.Add(6 * time.Second)
	w := work.NewWorker(h.bus)
	s.Register(w)
	w.OnError = func(err error) { t.Error(err) }
	w.Cycle(ctx)
	got, err := s.Progress(ctx, api.RunRef{ID: run.ID})
	if err != nil || got.Run.Status == "success" || got.Run.Status == "running" {
		t.Fatal("wake after revoke", got.Run, err)
	}
}

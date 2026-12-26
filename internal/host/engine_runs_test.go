package host

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine"
	graphs "github.com/Yui100901/matrestra/internal/modules/engine/app"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/modules/engine/domain"
	"github.com/Yui100901/matrestra/internal/modules/notes"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func runner(t *testing.T, h *roleLab) (context.Context, api.Binding) {
	_, ctx, grant := h.operator(t, "runner", "engine.create", "engine.read", "engine.edit", "engine.publish", "engine.run")
	return ctx, grant
}
func graphSequence(step api.GraphNode) api.GraphDraft {
	return api.GraphDraft{Nodes: []api.GraphNode{
		{ID: "entry", Type: "engine.start", Version: 1, Sources: []string{"MANUAL"}}, step, {ID: "end", Type: "engine.end", Version: 1},
	}, Edges: []api.GraphEdge{{From: "entry", To: step.ID}, {From: step.ID, To: "end"}}}
}
func TestGraphLocalRun(t *testing.T) {
	h := featureFixture(t, engine.Bundle)
	ctx, _ := runner(t, h)
	s := graphService(t, h)
	ref := publishGraph(t, s, ctx, graphExample())
	in := api.StartGraph{GraphRef: ref, Entry: "start", Key: "same", Inputs: []api.GraphValue{{Name: "n", Value: "0"}}}
	first, err := s.Start(ctx, in)
	if err != nil || first.Status != "success" {
		t.Fatal(first, err)
	}
	replay, err := s.Start(ctx, in)
	if err != nil || replay.ID != first.ID {
		t.Fatal(replay, err)
	}
	progress, err := s.Progress(ctx, api.RunRef{ID: first.ID})
	if err != nil || len(progress.Attempts) != 0 || len(progress.Steps[0].Outputs) != 0 || progress.Steps[6].Outputs[0].Value != "false" {
		t.Fatal(progress, err)
	}
	in.Inputs[0].Value = "90"
	if _, err := s.Start(ctx, in); !errors.Is(err, access.ErrConflict) {
		t.Fatal("idempotency mismatch", err)
	}
	in.Key = "new"
	if _, err := s.Start(h.admin, in); !errors.Is(err, access.ErrDenied) {
		t.Fatal(err)
	}
	history, err := s.History(ctx, ref)
	if err != nil || len(history) != 1 || history[0].Cause == "" {
		t.Fatal(history, err)
	}
	if j, err := h.bus.Claim(ctx, "local", time.Minute); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(j, err)
	}
	d := graphExample()
	d.Nodes[0].Sources = []string{"RESOURCE_EVENT"}
	in.GraphRef = publishGraph(t, s, ctx, d)
	if _, err := s.Start(ctx, in); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("manual on event entry", err)
	}
}

func TestGraphWaitRestartAndCancel(t *testing.T) {
	h := featureFixture(t, engine.Bundle)
	ctx, binding := runner(t, h)
	_, reader, _ := h.operator(t, "watch", "engine.read")
	s := graphService(t, h)
	secs := "60"
	d := graphSequence(api.GraphNode{ID: "wait", Type: "engine.wait", Version: 1, Inputs: []api.GraphInput{{Name: "seconds", Value: &secs}}})
	in := api.StartGraph{GraphRef: publishGraph(t, s, ctx, d), Entry: "entry", Key: "run1"}
	first, err := s.Start(ctx, in)
	if err != nil || first.Status != "running" {
		t.Fatal(first, err)
	}
	due := h.now.Add(time.Minute)
	h.now = h.now.Add(time.Second * 50)
	h.reopen()
	h.s = newAccounts(t, h.lab)
	s = graphService(t, h)
	w := work.NewWorker(h.bus)
	s.Register(w)
	w.OnError = func(err error) { t.Fatal(err) }
	w.Cycle(ctx)
	ref := api.RunRef{ID: first.ID}
	p, err := s.Progress(ctx, ref)
	if err != nil || p.Run.Status != "running" || p.Steps[1].DueAt != due.UnixMilli() || p.Steps[1].Status != "waiting" {
		t.Fatal(err, p)
	}
	h.now = due
	w.Cycle(ctx)
	if p, err := s.Progress(ctx, ref); err != nil || p.Run.Status != "success" || p.Run.Cause != first.Cause || len(p.Attempts) != 1 || p.Attempts[0].Generation != 1 {
		t.Fatal(err, p)
	}
	in.Key = "run2"
	second, err := s.Start(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	cancel := api.RunRef{ID: second.ID}
	if err := s.Cancel(reader, cancel); !errors.Is(err, access.ErrDenied) {
		t.Fatal("reader cancelled", err)
	}
	if err := s.Cancel(ctx, cancel); err != nil {
		t.Fatal(err)
	}
	in.Key = "run3"
	third, err := s.Start(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.s.Withdraw(h.admin, withdraw(binding)); err != nil {
		t.Fatal(err)
	}
	h.now = h.now.Add(2 * time.Minute)
	w.Cycle(reader)
	for _, id := range []string{second.ID, third.ID} {
		p, err := s.Progress(reader, api.RunRef{ID: id})
		if err != nil || p.Run.Status != "cancelled" || p.Steps[2].Iteration != 0 {
			t.Fatal(p, err)
		}
	}
}

type sampleAction struct {
	snapshot                graphs.Operation
	authorize, send, lookup int
	original                string
	evidence                bool
}

func (a *sampleAction) Authorize(_ context.Context, _ *sql.Tx, op graphs.Operation) error {
	a.snapshot = op
	a.authorize++
	if op.Actor.Member == "" || op.Run.Cause == "" {
		return access.ErrDenied
	}
	return nil
}
func (a *sampleAction) Execute(_ context.Context, op graphs.Operation) (domain.Result, error) {
	a.send++
	a.original = op.Job.ID
	return domain.Result{}, errors.New("receipt lost")
}
func (a *sampleAction) Lookup(_ context.Context, op graphs.Operation) (domain.Result, error) {
	a.lookup++
	if op.Job.ID != a.original || !a.evidence {
		return domain.Result{}, errors.New("result unknown")
	}
	return domain.Result{Status: "success"}, nil
}

func TestGraphLostLeaseNoSecondSend(t *testing.T) {
	for _, evidence := range []bool{false, true} {
		h := featureFixture(t, engine.Bundle, notes.Bundle)
		ctx, _ := runner(t, h)
		action := &sampleAction{}
		spec := api.StepSpec{Provider: "notes", Type: "notes.echo", Title: "演练", Version: 1, Recovery: "query", Timeout: 5}
		s, err := graphs.WithProviders(h.runtime(), graphs.Provider{Spec: spec, Handler: action})
		if err != nil {
			t.Fatal(err)
		}
		d := graphSequence(api.GraphNode{ID: "device", Type: "notes.echo", Version: 1})
		in := api.StartGraph{GraphRef: publishGraph(t, s, ctx, d), Entry: "entry", Key: "send"}
		h.activate(t, "notes", false)
		if _, err := s.Start(ctx, in); !errors.Is(err, access.ErrConflict) {
			t.Fatal("missing provider", err)
		}
		h.activate(t, "notes", true)
		run, err := s.Start(ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		w := work.NewWorker(h.bus)
		s.Register(w)
		handler := w.Handlers[work.Route{Module: "engine", Name: "step"}]
		one, err := h.bus.Claim(ctx, "first", time.Second)
		if err != nil {
			t.Fatal(err)
		}
		late, err := handler(ctx, one)
		if err != nil {
			t.Fatal(err)
		}
		guard := func(op graphs.Operation) error {
			return h.bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error { return s.GuardTask(ctx, tx, op.Task) })
		}
		op := action.snapshot
		if err := guard(op); err != nil || op.Step != "device" || op.Run.Source != "MANUAL" || op.Job.ID != one.ID {
			t.Fatal(err, op)
		}
		bad := op
		bad.Inputs = []api.GraphValue{{Name: "a", Value: "extra"}}
		if !errors.Is(guard(bad), work.ErrLease) {
			t.Fatal("tampered task input")
		}
		h.now = h.now.Add(time.Second)
		if !errors.Is(guard(op), work.ErrLease) {
			t.Fatal("guarded expired lease")
		}
		two, err := h.bus.Claim(ctx, "second", time.Second)
		if err != nil || one.ID != two.ID || two.Generation != 2 {
			t.Fatal(two, err)
		}
		action.evidence = evidence
		fresh, err := handler(ctx, two)
		if err != nil {
			t.Fatal(err)
		}
		if !errors.Is(guard(action.snapshot), work.ErrLease) {
			t.Fatal("lookup may not write")
		}
		if err := h.bus.Finish(ctx, two, fresh); err != nil {
			t.Fatal(err)
		}
		if err := h.bus.Finish(ctx, one, late); !errors.Is(err, work.ErrLease) {
			t.Fatal("stale", err)
		}
		if err := h.bus.Finish(ctx, two, fresh); !errors.Is(err, work.ErrLease) {
			t.Fatal("duplicate", err)
		}
		p, err := s.Progress(ctx, api.RunRef{ID: run.ID})
		want := "review"
		if evidence {
			want = "success"
		}
		if err != nil || p.Run.Status != want || action.send != 1 || action.lookup != 2 || action.authorize != 2 || len(p.Attempts) != 2 || p.Attempts[0].Status != "lost" || p.Attempts[1].Status != want {
			t.Fatal(p, action, err)
		}
	}
}

func TestGraphDirectoryPinnedRunAndScope(t *testing.T) {
	h := featureFixture(t, engine.Bundle)
	ctx, _ := runner(t, h)
	s := graphService(t, h)
	ref := publishGraph(t, s, ctx, graphExample())
	other := publishGraph(t, s, ctx, graphExample())
	reader, read := h.account(t, "reader")
	h.bind(t, reader, h.create(t, "only-one", "engine.read"), contract.Scope(ref.ID))
	one := func() api.GraphSummary {
		t.Helper()
		list, err := s.List(read)
		if err != nil || len(list) != 1 || list[0].ID != ref.ID {
			t.Fatal("scope", list, err)
		}
		return list[0]
	}
	if g := one(); g.Recent != nil || g.Latest != 1 || g.PublishedRevision != g.Revision {
		t.Fatal("empty", g)
	}
	start := func(graph api.GraphRef, key string) api.GraphRun {
		t.Helper()
		r, err := s.Start(ctx, api.StartGraph{GraphRef: graph, Entry: "start", Key: key, Inputs: []api.GraphValue{{Name: "n", Value: "1"}}})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	earlier := start(ref, "first")
	latest := start(ref, "second")
	if earlier.StartedAt != latest.StartedAt {
		t.Fatal("fixture must exercise identical timestamps")
	}
	foreign := start(other, "other")
	if _, err := s.Progress(read, api.RunRef{ID: foreign.ID}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("other run", err)
	}
	in := api.SaveGraph{ID: ref.ID, Revision: 1, Name: "第二版", Draft: graphExample()}
	in.Draft.Nodes[0].Label = "第二次发版"
	saved, err := s.Save(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if g := one(); g.Revision != saved.Revision || g.PublishedRevision != 1 {
		t.Fatal("draft", g)
	}
	in.Revision = saved.Revision
	preview, err := s.Preview(ctx, in)
	if err != nil || preview.Plan == nil {
		t.Fatal(err, preview)
	}
	if _, err := s.Publish(ctx, api.PublishGraph{ID: in.ID, Revision: in.Revision, Digest: preview.Plan.Digest}); err != nil {
		t.Fatal(err)
	}
	g := one()
	if g.Latest != 2 || g.PublishedRevision != in.Revision || g.Recent == nil ||
		g.Recent.ID != latest.ID || g.Recent.Status != latest.Status || g.Recent.StartedAt != latest.StartedAt || g.Recent.Version != 1 {
		t.Fatal("latest run must keep original version", g, g.Recent)
	}
}

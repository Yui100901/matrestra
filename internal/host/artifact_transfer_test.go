package host

import (
	"crypto/rand"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func TestTypedUpstreamArtifact(t *testing.T) {
	h := automationLab(t)
	s, ctx := h.svc, h.operatorCtx
	one, two := rand.Text(), rand.Text()
	a := api.GraphPort{Name: "primary", Kind: "artifact"}
	b := api.GraphPort{Name: "secondary", Kind: "artifact"}
	p := api.GraphDraft{Nodes: []api.GraphNode{
		{ID: "source", Type: "engine.start", Version: 1, Sources: []string{"MANUAL"}, Parameters: []api.GraphPort{a, b}},
		{ID: "done", Type: "engine.end", Version: 1, Outputs: []api.GraphPort{a, b}, Inputs: []api.GraphInput{{Name: a.Name, From: "source", Port: a.Name}, {Name: b.Name, From: "source", Port: b.Name}}},
	}, Edges: []api.GraphEdge{{From: "source", To: "done"}}}
	parent := publishGraph(t, s, ctx, p)
	c := api.GraphPort{Name: "selected", Kind: "artifact", Required: true, Overrides: []string{"UPSTREAM"}}
	p.Nodes[0].Sources = []string{"UPSTREAM"}
	p.Nodes[0].Parameters = []api.GraphPort{c}
	c.Overrides = nil
	p.Nodes[1].Outputs = []api.GraphPort{c}
	p.Nodes[1].Inputs = []api.GraphInput{{Name: c.Name, From: "source", Port: c.Name}}
	child := publishGraph(t, s, ctx, p)
	rule := api.RuleSpec{GraphID: child.ID, Version: child.Version, Source: "UPSTREAM", Entry: "source", Upstream: parent}
	invalid := func(v api.RuleSpec) {
		t.Helper()
		trial, err := s.Trial(ctx, v)
		if err != nil || trial.Allowed {
			t.Fatal("unexpected binding", trial, err)
		}
	}
	invalid(rule)
	rule.Artifact = &api.ArtifactBinding{End: "source", Output: b.Name, Parameter: c.Name}
	invalid(rule)
	rule.Artifact.End = "done"
	rule.Inputs = []api.GraphValue{{Name: c.Name, Value: one}}
	invalid(rule)
	rule.Inputs = nil
	if trial, err := s.Trial(ctx, rule); err != nil || !trial.Allowed {
		t.Fatal(trial, err)
	}
	h.enable(t, rule)
	w := work.NewWorker(h.bus)
	s.Register(w)
	w.OnError = func(err error) { t.Error(err) }
	start := func(extra ...api.GraphValue) api.GraphRun {
		run, err := s.Start(ctx, api.StartGraph{GraphRef: parent, Key: rand.Text(), Entry: "source", Inputs: append([]api.GraphValue{{Name: a.Name, Value: one}}, extra...)})
		if err != nil || run.Status != "success" {
			t.Fatal(run, err)
		}
		w.Cycle(ctx)
		return run
	}
	start()
	if v, err := s.History(ctx, child); err != nil || len(v) != 0 {
		t.Fatal("missing output triggered child", v, err)
	}
	selected := start(api.GraphValue{Name: b.Name, Value: two})
	runs, err := s.History(ctx, child)
	if err != nil || len(runs) != 1 || runs[0].Parent != selected.ID {
		t.Fatal(runs, err)
	}
	result, err := s.Progress(ctx, api.RunRef{ID: runs[0].ID})
	if err != nil || len(result.Steps[1].Outputs) != 1 || result.Steps[1].Outputs[0].Value != two {
		t.Fatal(result, err)
	}
}

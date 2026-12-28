package host

import (
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func TestUpstreamResultDispatch(t *testing.T) {
	h := automationLab(t)
	s, ctx := h.svc, h.operatorCtx
	draft := graphSequence(api.GraphNode{ID: "pause", Type: "engine.wait", Version: 1, Inputs: []api.GraphInput{{Name: "seconds", From: "entry", Port: "duration"}}})
	draft.Nodes[0].Parameters = []api.GraphPort{{Name: "duration", Kind: "number", Required: true}}
	parent := publishGraph(t, s, ctx, draft)
	w := work.NewWorker(h.bus)
	s.Register(w)
	w.OnError = func(err error) { t.Fatal(err) }
	dispatch := func() {
		for range 4 {
			w.Cycle(ctx)
		}
	}
	handler := func(event string) (api.GraphRef, api.GraphRule) {
		child, rule := h.draft(t, "UPSTREAM")
		rule.Upstream = parent
		rule.Event = "unsupported"
		if trial, err := s.Trial(ctx, rule); err != nil || trial.Allowed || trial.Reason != "invalid" {
			t.Fatal("invalid event accepted", trial, err)
		}
		rule.Event = event
		return child, h.enable(t, rule)
	}
	onSuccess, _ := handler("")
	onFailure, failureRule := handler("failed")
	onFinished, _ := handler("finished")
	start := func(key, seconds, status string) string {
		in := api.StartGraph{GraphRef: parent, Entry: "entry", Key: key, Inputs: []api.GraphValue{{Name: "duration", Value: seconds}}}
		x, err := s.Start(ctx, in)
		if err != nil || x.Status != status {
			t.Fatal(key, x.Status, err)
		}
		return x.ID
	}
	check := func(ref api.GraphRef, parents ...string) {
		t.Helper()
		runs, err := s.History(ctx, ref)
		if err != nil || len(runs) != len(parents) {
			t.Fatal("history", parents, runs, err)
		}
		for i, run := range runs {
			if run.Source != "UPSTREAM" || run.Status != "success" || run.Parent != parents[i] {
				t.Fatal("handler", i, parents, run)
			}
		}
	}
	bad := start("bad", "-1", "failed")
	dispatch()
	check(onFailure, bad)
	check(onFinished, bad)
	check(onSuccess)
	h.now = h.now.Add(time.Second)
	cancel := start("cancel", "90", "running")
	dispatch()
	check(onFinished, bad)
	if err := s.Cancel(ctx, api.RunRef{ID: cancel}); err != nil {
		t.Fatal(err)
	}
	dispatch()
	check(onFinished, cancel, bad)
	check(onFailure, bad)
	h.now = h.now.Add(time.Second)
	good := start("good", "2", "running")
	h.now = h.now.Add(3 * time.Second)
	dispatch()
	check(onSuccess, good)
	check(onFinished, good, cancel, bad)
	check(onFailure, bad)
	h.now = h.now.Add(time.Second)
	later := start("later", "0", "failed")
	h.change(t, api.RuleChange{Action: "disable", RuleRef: failureRule.RuleRef})
	dispatch()
	check(onSuccess, good)
	check(onFailure, bad)
	check(onFinished, later, good, cancel, bad)
}

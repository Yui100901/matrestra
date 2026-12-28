package domain

import (
	"slices"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
)

func parallelFixture(t *testing.T) (*Registry, api.GraphDraft) {
	t.Helper()
	value := api.GraphPort{Name: "value", Kind: "text", Required: true}
	r, err := NewRegistry(api.StepSpec{Type: "demo.make", Provider: "demo", Title: "生成", Version: 1, Timeout: 5, Recovery: "query", Outputs: []api.GraphPort{value}},
		api.StepSpec{Type: "demo.send", Provider: "demo", Title: "发布", Version: 1, Timeout: 5, Recovery: "query", Inputs: []api.GraphPort{value}})
	if err != nil {
		t.Fatal(err)
	}
	return r, api.GraphDraft{Nodes: []api.GraphNode{
		{ID: "start", Type: "engine.start", Version: 1, Sources: []string{"MANUAL"}},
		{ID: "fork", Type: "engine.parallel", Version: 1},
		{ID: "left", Type: "demo.make", Version: 1},
		{ID: "right", Type: "demo.make", Version: 1},
		{ID: "merge", Type: "engine.join", Version: 1},
		{ID: "check", Type: "engine.concat", Version: 1, Inputs: []api.GraphInput{{Name: "left", From: "left", Port: "value"}, {Name: "right", From: "right", Port: "value"}}},
		{ID: "deploy", Type: "demo.send", Version: 1, Inputs: []api.GraphInput{{Name: "value", From: "check", Port: "value"}}},
		{ID: "end", Type: "engine.end", Version: 1},
	}, Edges: []api.GraphEdge{
		{From: "start", To: "fork"}, {From: "fork", To: "left"}, {From: "fork", To: "right"},
		{From: "left", To: "merge"}, {From: "right", To: "merge"}, {From: "merge", To: "check"},
		{From: "check", To: "deploy"}, {From: "deploy", To: "end"},
	}}
}

func TestParallelOutputsRequireAllSuccessEdges(t *testing.T) {
	r, d := parallelFixture(t)
	plan, issues := r.Compile(d)
	if len(issues) > 0 {
		t.Fatal(issues)
	}
	now := time.Now()
	for _, outcome := range []string{"success", "failed", "partial", "timeout", "review", "skipped", "edge_missing", "empty_output", "missing_value"} {
		t.Run(outcome, func(t *testing.T) {
			x := Begin(plan, "start", nil)
			jobs, status := x.Advance(plan, now)
			if status != "running" || len(jobs) != 2 {
				t.Fatal(jobs, status)
			}
			accept := func(job Dispatch, state string) {
				v := Result{Status: state, Outputs: []api.GraphValue{{Name: "value", Value: job.Node.ID}}}
				if state == "empty_output" {
					v = Result{Status: "success"}
				}
				if err := x.Accept(plan, job, v); err != nil {
					t.Fatal(err)
				}
			}
			accept(jobs[1], "success")
			if dispatched, _ := x.Advance(plan, now); len(dispatched) != 0 || x.Step("merge").Status != "pending" {
				t.Fatal("early join", x)
			}
			switch outcome {
			case "skipped":
				x.Step("left").Status = "skipped"
			case "edge_missing":
				accept(jobs[0], "success")
				x.Step("left").Selected = nil
			case "missing_value":
				accept(jobs[0], "success")
				x.Step("left").Outputs = nil
			default:
				accept(jobs[0], outcome)
			}
			dispatched, state := x.Advance(plan, now)
			if outcome != "success" {
				if len(dispatched) != 0 || state == "success" || x.Step("deploy").Iteration != 0 {
					t.Fatal("invalid parallel dispatch", x, state)
				}
				return
			}
			if len(dispatched) != 1 || dispatched[0].Node.ID != "deploy" || dispatched[0].Inputs[0].Value != "leftright" {
				t.Fatal(dispatched)
			}
		})
	}
}

func TestParallelOutputScopeExcludesBypasses(t *testing.T) {
	addStart := func(d *api.GraphDraft, to string) {
		d.Nodes = append(d.Nodes, api.GraphNode{ID: "other", Type: "engine.start", Version: 1, Sources: []string{"MANUAL"}})
		d.Edges = append(d.Edges, api.GraphEdge{From: "other", To: to})
	}
	for name, mutate := range map[string]func(*api.GraphDraft){
		"other entry":         func(d *api.GraphDraft) { addStart(d, "left") },
		"unrelated parent":    func(d *api.GraphDraft) { addStart(d, "merge") },
		"tail bypass":         func(d *api.GraphDraft) { addStart(d, "check") },
		"conditional arm":     func(d *api.GraphDraft) { d.Edges[1].When = "partial" },
		"partial result":      func(d *api.GraphDraft) { d.Edges[3].When = "partial" },
		"continue on failure": func(d *api.GraphDraft) { d.Nodes[2].Continue = true },
		"another exit":        func(d *api.GraphDraft) { d.Edges = append(d.Edges, api.GraphEdge{From: "right", To: "end"}) },
		"one arm only":        func(d *api.GraphDraft) { d.Edges[4].To = "end"; d.Nodes[4].Type = "demo.make" },
		"branch instead of fork": func(d *api.GraphDraft) {
			value := "true"
			d.Nodes[1].Type = "engine.branch"
			d.Nodes[1].Inputs = []api.GraphInput{{Name: "condition", Value: &value}}
			d.Edges[1].When = "true"
			d.Edges[2].When = "false"
		},
	} {
		t.Run(name, func(t *testing.T) {
			r, d := parallelFixture(t)
			mutate(&d)
			_, issues := r.Compile(d)
			if !slices.ContainsFunc(issues, func(v api.GraphIssue) bool {
				return v.Node == "check" && (v.Field == "inputs.left" || v.Field == "inputs.right")
			}) {
				t.Fatal("expected scope rejection", issues)
			}
		})
	}
}

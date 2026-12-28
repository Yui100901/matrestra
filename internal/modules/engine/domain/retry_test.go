package domain

import (
	"slices"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
)

func TestSingleDeployKeepsOnlySelectedInputsAndNeverAdvances(t *testing.T) {
	left, right := "target-a@3", "target-b@7"
	install := func(id string, target *string) api.GraphNode {
		return api.GraphNode{ID: id, Type: "delivery.deploy", Version: 1, Inputs: []api.GraphInput{
			{Name: "target", Value: target}, {Name: "artifact", From: "build", Port: "web"},
		}}
	}
	plan := api.GraphPlan{
		Order: []string{"start", "build", "one", "two", "end"},
		Draft: api.GraphDraft{
			Nodes: []api.GraphNode{{ID: "start", Type: "engine.start"}, {ID: "build", Type: "delivery.shell"}, install("one", &left), install("two", &right), {ID: "end", Type: "engine.end"}},
			Edges: []api.GraphEdge{{From: "start", To: "build"}, {From: "build", To: "one"}, {From: "one", To: "two"}, {From: "two", To: "end"}},
		},
		Steps: []api.StepSpec{{Type: "delivery.deploy", Version: 1, Provider: "delivery", Recovery: "query",
			Inputs: []api.GraphPort{{Name: "target", Kind: "text", Required: true}, {Name: "artifact", Kind: "text", Required: true}}}},
	}
	original := Execution{Steps: []api.RunStep{
		{Node: "start", Status: "success", Iteration: 1, Outputs: []api.GraphValue{{Name: "repository", Value: "pinned"}}},
		{Node: "build", Status: "success", Iteration: 1, Outputs: []api.GraphValue{{Name: "web", Value: "fixed"}, {Name: "other", Value: "unused"}}},
		{Node: "one", Status: "failed", Iteration: 1},
		{Node: "two", Status: "skipped"}, {Node: "end", Status: "skipped"},
	}}
	d, peers := original.BatchDeploy(plan, "start", "one")
	if !slices.Equal(peers, []string{right}) {
		t.Fatal("failed first batch")
	}
	if _, peers := original.BatchDeploy(plan, "start", "two"); len(peers) > 0 {
		t.Fatal("skipped machine")
	}
	if _, peers := original.BatchDeploy(plan, "start", "build"); len(peers) > 0 {
		t.Fatal("rebuild")
	}
	next, err := original.SingleDeploy("start", d, api.DeployRetryRef{Operation: "failed", RunID: "batch"})
	if err != nil || next.Step("two") != nil || next.Step("end") != nil || len(next.Step("build").Outputs) != 1 {
		t.Fatal("unsafe isolation", err, next)
	}
	check, err := next.Dispatch(plan, "one")
	if err != nil || !slices.Equal(d.Inputs, check.Inputs) {
		t.Fatal("changed input", check, err)
	}
	if err := next.Accept(plan, check, Result{Status: "success"}); err != nil {
		t.Fatal(err)
	}
	if jobs, status := next.Advance(plan, time.Now()); status != "success" || len(jobs) != 0 || len(next.Step("one").Selected) != 0 {
		t.Fatal("ran a downstream step", jobs, status)
	}
	if original.Step("one").Status != "failed" {
		t.Fatal("changed original")
	}
	right = left
	if _, peers := original.BatchDeploy(plan, "start", "one"); len(peers) > 0 {
		t.Fatal("single machine")
	}
	right = "target-b@7"
	plan.Draft.Edges = plan.Draft.Edges[:2]
	if _, peers := original.BatchDeploy(plan, "start", "one"); len(peers) > 0 {
		t.Fatal("unrelated entry")
	}
}

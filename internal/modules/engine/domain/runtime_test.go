package domain

import (
	"slices"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
)

func TestCalculationAndEntryPolicy(t *testing.T) {
	r, _ := NewRegistry()
	p, issues := r.Compile(calculation())
	if len(issues) > 0 {
		t.Fatal(issues)
	}
	for _, source := range []string{"WEBHOOK", "APP", "API", ""} {
		if _, err := Entry(p, "start", source, []api.GraphValue{{Name: "n", Value: "1"}}); err == nil {
			t.Fatal(source)
		}
	}
	for _, inputs := range [][]api.GraphValue{nil, {{Name: "n", Value: "false"}}, {{Name: "n", Value: "1"}, {Name: "n", Value: "2"}}} {
		if _, err := Entry(p, "start", "MANUAL", inputs); err == nil {
			t.Fatal(inputs)
		}
	}
	for _, tc := range []struct{ n, skip, want string }{{"2", "no", "true"}, {"0", "yes", "false"}} {
		in, err := Entry(p, "start", "MANUAL", []api.GraphValue{{Name: "n", Value: tc.n}})
		if err != nil {
			t.Fatal(err)
		}
		x := Begin(p, "start", in)
		jobs, status := x.Advance(p, time.Now())
		if status != "success" || len(jobs) != 0 || x.Step(tc.skip).Status != "skipped" || x.Step("join").Iteration != 1 || x.Step("end").Outputs[0].Value != tc.want {
			t.Fatal(tc, x)
		}
	}
}

func TestSelectedParentsAndSingleJoin(t *testing.T) {
	r, _ := NewRegistry(api.StepSpec{Type: "demo.echo", Provider: "demo", Title: "示例", Version: 1, Timeout: 5, Recovery: "query"})
	d := api.GraphDraft{Nodes: []api.GraphNode{
		{ID: "a", Type: "engine.start", Version: 1, Sources: []string{"MANUAL"}},
		{ID: "b", Type: "engine.start", Version: 1, Sources: []string{"APP"}},
		{ID: "parallel", Type: "engine.parallel", Version: 1},
		{ID: "alt", Type: "demo.echo", Version: 1},
		{ID: "left", Type: "demo.echo", Version: 1, Continue: true},
		{ID: "right", Type: "demo.echo", Version: 1},
		{ID: "join", Type: "engine.join", Version: 1},
		{ID: "finish", Type: "engine.end", Version: 1},
	}, Edges: []api.GraphEdge{
		{From: "a", To: "parallel"}, {From: "b", To: "alt"},
		{From: "parallel", To: "left"}, {From: "parallel", To: "right"},
		{From: "left", To: "join"}, {From: "right", To: "join", When: "partial"}, {From: "alt", To: "join"}, {From: "join", To: "finish"},
	}}
	p, issues := r.Compile(d)
	if len(issues) > 0 {
		t.Fatal(issues)
	}
	now := time.Now()
	x := Begin(p, "a", nil)
	jobs, status := x.Advance(p, now)
	if status != "running" || len(jobs) != 2 || jobs[0].Node.ID != "left" || jobs[1].Node.ID != "right" || x.Step("alt").Status != "skipped" {
		t.Fatal(x)
	}
	if err := x.Accept(p, jobs[1], Result{Status: "partial"}); err != nil {
		t.Fatal(err)
	}
	if jobs, status := x.Advance(p, now); status != "running" || len(jobs) != 0 || x.Step("join").Status != "pending" {
		t.Fatal(x)
	}
	if err := x.Accept(p, jobs[0], Result{Status: "failed"}); err != nil {
		t.Fatal(err)
	}
	if jobs, status := x.Advance(p, now); status != "partial" || len(jobs) != 0 || x.Step("join").Iteration != 1 || x.Step("finish").Status != "success" {
		t.Fatal(x)
	}
	if x.Accept(p, jobs[0], Result{Status: "success"}) == nil {
		t.Fatal("duplicate")
	}
	x = Begin(p, "b", nil)
	if jobs, _ := x.Advance(p, now); len(jobs) != 1 || jobs[0].Node.ID != "alt" {
		t.Fatal(x)
	}
}

func TestSwitchAndBoundedWait(t *testing.T) {
	r, _ := NewRegistry()
	d := api.GraphDraft{Nodes: []api.GraphNode{
		{ID: "start", Type: "engine.start", Version: 1, Sources: []string{"API"}},
		{ID: "choose", Type: "engine.switch", Version: 1, Inputs: []api.GraphInput{{Name: "case", Value: lit("unknown")}}},
		{ID: "pause", Type: "engine.wait", Version: 1, Repeat: 2, Inputs: []api.GraphInput{{Name: "seconds", Value: lit("10")}}},
		{ID: "finish", Type: "engine.end", Version: 1},
	}, Edges: []api.GraphEdge{{From: "start", To: "choose"}, {From: "choose", To: "finish", When: "quick"}, {From: "choose", To: "pause", When: "default"}, {From: "pause", To: "finish"}}}
	p, issues := r.Compile(d)
	if len(issues) > 0 {
		t.Fatal(issues)
	}
	x := Begin(p, "start", nil)
	now := time.Unix(100, 0)
	for i := 1; i <= 2; i++ {
		jobs, status := x.Advance(p, now)
		now = now.Add(10 * time.Second)
		if status != "running" || len(jobs) != 1 || jobs[0].DueAt != now.UnixMilli() || jobs[0].Iteration != i {
			t.Fatal(x)
		}
		if err := x.Accept(p, jobs[0], Result{Status: "success"}); err != nil {
			t.Fatal(err)
		}
	}
	if j, s := x.Advance(p, now); len(j) != 0 || s != "success" || !slices.Equal(x.Step("choose").Selected, []int{2}) {
		t.Fatal(x)
	}
}

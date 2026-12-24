package domain

import (
	"reflect"
	"slices"
	"testing"

	"github.com/Yui100901/matrestra/api"
)

func lit(s string) *string { return &s }

func calculation() api.GraphDraft {
	return api.GraphDraft{
		Nodes: []api.GraphNode{
			{ID: "start", Type: "engine.start", Version: 1, Sources: []string{"MANUAL"}, Parameters: []api.GraphPort{{Name: "n", Kind: "number", Required: true}}},
			{ID: "test", Type: "engine.greater", Version: 1, Inputs: []api.GraphInput{{Name: "left", From: "start", Port: "n"}, {Name: "right", Value: lit("0")}}},
			{ID: "choice", Type: "engine.branch", Version: 1, Inputs: []api.GraphInput{{Name: "condition", From: "test", Port: "value"}}},
			{ID: "yes", Type: "engine.add", Version: 1, Inputs: []api.GraphInput{{Name: "left", From: "start", Port: "n"}, {Name: "right", Value: lit("1")}}},
			{ID: "no", Type: "engine.add", Version: 1, Inputs: []api.GraphInput{{Name: "left", From: "start", Port: "n"}, {Name: "right", Value: lit("-1")}}},
			{ID: "join", Type: "engine.join", Version: 1},
			{ID: "end", Type: "engine.end", Version: 1, Outputs: []api.GraphPort{{Name: "positive", Kind: "boolean", Required: true}}, Inputs: []api.GraphInput{{Name: "positive", From: "test", Port: "value"}}},
		},
		Edges: []api.GraphEdge{{From: "start", To: "test"}, {From: "test", To: "choice"}, {From: "choice", To: "yes", When: "true"}, {From: "choice", To: "no", When: "false"}, {From: "yes", To: "join"}, {From: "no", To: "join"}, {From: "join", To: "end"}},
	}
}

func TestDeterministicCalculation(t *testing.T) {
	r, err := NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	d := calculation()
	plan, issues := r.Compile(d)
	if len(issues) > 0 || !r.Available(plan) || len(plan.Steps) != 6 || !slices.Equal(plan.Order, []string{"start", "test", "choice", "yes", "no", "join", "end"}) {
		t.Fatal(issues, plan.Order)
	}
	slices.Reverse(d.Nodes)
	again, issues := r.Compile(d)
	if len(issues) > 0 || !reflect.DeepEqual(plan, again) {
		t.Fatal("unstable plan")
	}
	d.Nodes[0].Inputs[0].From = "changed"
	*d.Nodes[2].Inputs[1].Value = "8"
	if !r.Available(plan) {
		t.Fatal("draft aliased plan")
	}
	plan.Steps[0].Recovery = "manual"
	if r.Available(plan) {
		t.Fatal("changed contract")
	}
}

func TestDiagnostics(t *testing.T) {
	r, _ := NewRegistry()
	for _, tc := range []struct {
		node, field string
		change      func(*api.GraphDraft)
	}{
		{"test", "inputs.left", func(d *api.GraphDraft) { d.Nodes[1].Inputs = d.Nodes[1].Inputs[1:] }},
		{"choice", "inputs.condition", func(d *api.GraphDraft) {
			d.Nodes[2].Inputs[0] = api.GraphInput{Name: "condition", From: "start", Port: "n"}
		}},
		{"choice", "when", func(d *api.GraphDraft) { d.Edges[3].When = "other" }},
		{"choice", "edges", func(d *api.GraphDraft) { d.Edges = append(d.Edges, api.GraphEdge{From: "join", To: "choice"}) }},
		{"end", "edges", func(d *api.GraphDraft) { d.Edges = d.Edges[:6] }},
		{"end", "inputs.positive", func(d *api.GraphDraft) { d.Nodes[6].Inputs[0].From = "yes"; d.Nodes[6].Outputs[0].Kind = "number" }},
		{"start", "sources", func(d *api.GraphDraft) { d.Nodes[0].Sources = nil }},
		{"start", "sources", func(d *api.GraphDraft) { d.Nodes[0].Sources = []string{"APP", "APP"} }},
		{"start", "sources", func(d *api.GraphDraft) { d.Nodes[0].Sources = []string{"AI"} }},
		{"start", "parameters", func(d *api.GraphDraft) { d.Nodes[0].Parameters[0].Default = lit("NaN") }},
		{"yes", "repeat", func(d *api.GraphDraft) { d.Nodes[3].Repeat = 101 }},
		{"yes", "version", func(d *api.GraphDraft) { d.Nodes[3].Version = 2 }},
	} {
		d := calculation()
		tc.change(&d)
		plan, issues := r.Compile(d)
		if plan.Digest != "" || !slices.ContainsFunc(issues, func(i api.GraphIssue) bool { return i.Node == tc.node && i.Field == tc.field && i.Reason != "" }) {
			t.Errorf("%s.%s: %v", tc.node, tc.field, issues)
		}
	}
}

func TestVersionedProviderAndSharedTail(t *testing.T) {
	custom := api.StepSpec{Type: "demo.echo", Provider: "demo", Title: "转发", Version: 1, Timeout: 5, Permissions: []string{"demo.use"}, Recovery: "query"}
	if _, err := NewRegistry(custom, custom); err == nil {
		t.Fatal("duplicate")
	}
	r, err := NewRegistry(custom)
	if err != nil {
		t.Fatal(err)
	}
	custom.Permissions[0] = "demo.altered"
	if r.Catalog()[0].Permissions[0] != "demo.use" {
		t.Fatal("mutable registry")
	}
	d := api.GraphDraft{Nodes: []api.GraphNode{
		{ID: "a", Type: "engine.start", Version: 1, Sources: []string{}},
		{ID: "b", Type: "engine.start", Version: 1, Sources: []string{"APP"}},
		{ID: "step", Type: "demo.echo", Version: 1, Repeat: 3},
		{ID: "end", Type: "engine.end", Version: 1},
	}, Edges: []api.GraphEdge{{From: "a", To: "step"}, {From: "b", To: "step"}, {From: "step", To: "end"}}}
	plan, issues := r.Compile(d)
	if len(issues) != 0 || !r.Available(plan) {
		t.Fatal(issues)
	}
	bare, _ := NewRegistry()
	if bare.Available(plan) {
		t.Fatal("provider removed")
	}
	if _, issues := bare.Compile(d); len(issues) == 0 {
		t.Fatal("missing provider")
	}
	v1 := r.Catalog()[0]
	v2 := custom
	v2.Version = 2
	extended, err := NewRegistry(v1, v2)
	if err != nil || !extended.Available(plan) {
		t.Fatal("upgrade drift", err)
	}
	incompatible, _ := NewRegistry(custom)
	if incompatible.Available(plan) {
		t.Fatal("same version redefined")
	}
}

func TestTypedLiterals(t *testing.T) {
	for _, tc := range []struct {
		k, v string
		ok   bool
	}{
		{"boolean", "false", true}, {"boolean", "0", false}, {"number", "0", true}, {"number", "Inf", false}, {"text", "", true},
		{"text", "password=example", false}, {"text", "https://a:b@example.org", false}, {"credential", "id@3", true}, {"credential", "raw", false},
	} {
		if ValidValue(api.GraphPort{Kind: tc.k}, tc.v) != tc.ok {
			t.Error(tc.k, tc.v)
		}
	}
}

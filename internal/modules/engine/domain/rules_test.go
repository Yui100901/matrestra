package domain

import (
	"testing"

	"github.com/Yui100901/matrestra/api"
)

func TestComputationOnlyChecksEveryReachableBranch(t *testing.T) {
	d := api.GraphDraft{
		Nodes: []api.GraphNode{
			{ID: "local", Type: "engine.start", Version: 1},
			{ID: "other", Type: "engine.start", Version: 1},
			{ID: "switch", Type: "engine.branch", Version: 1},
			{ID: "math", Type: "engine.add", Version: 1},
			{ID: "effect", Type: "delivery.shell", Version: 1},
			{ID: "end", Type: "engine.end", Version: 1},
		},
		Edges: []api.GraphEdge{
			{From: "local", To: "switch"},
			{From: "switch", To: "math", When: "true"},
			{From: "math", To: "end"},
			{From: "other", To: "effect"},
			{From: "effect", To: "end"},
		},
	}
	if !ComputationOnly(d, "local") || ComputationOnly(d, "other") || ComputationOnly(d, "missing") || ComputationOnly(d, "math") {
		t.Fatal("entry scope")
	}
	d.Edges = append(d.Edges, api.GraphEdge{From: "switch", To: "effect", When: "false"})
	for _, kind := range []string{"engine.call", "delivery.shell", "containers.deploy", "engine.future"} {
		d.Nodes[4].Type = kind
		if ComputationOnly(d, "local") {
			t.Fatal("unreviewed step", kind)
		}
	}
	d.Nodes[4].Type = "engine.concat"
	if !ComputationOnly(d, "local") {
		t.Fatal("pure branches")
	}
	d.Nodes[4].Version++
	if ComputationOnly(d, "local") {
		t.Fatal("unreviewed version")
	}
}

package app

import (
	"testing"

	"github.com/Yui100901/matrestra/api"
)

func TestGraphServiceEntryPins(t *testing.T) {
	pin, other := "site@3", "worker@4"
	target := func(id, entry string) api.GraphNode {
		return api.GraphNode{ID: id, Type: "delivery.deploy", Inputs: []api.GraphInput{{Name: "target", From: entry, Port: "service"}}}
	}
	d := api.GraphDraft{Nodes: []api.GraphNode{
		{ID: "worker", Type: "engine.start", Parameters: []api.GraphPort{{Name: "service", Kind: "text", Default: &other}}},
		{ID: "site", Label: "发布", Type: "engine.start", Parameters: []api.GraphPort{{Name: "service", Kind: "text", Default: &pin}}},
		target("a", "worker"), target("b", "site"), target("c", "site"), target("disconnected", "site"),
	}, Edges: []api.GraphEdge{{From: "worker", To: "a"}, {From: "site", To: "b"}, {From: "b", To: "c"}, {From: "c", To: "b"}}}
	v := api.GraphServiceStart{TargetID: "site", Revision: 3}
	pins := servicePins(d)
	if len(pins["site"]) != 1 || pins["site"][0].ID != "site" || pins["site"][0].Label != "发布" || len(pins["worker"]) != 1 {
		t.Fatal(pins)
	}
	if !matchesServiceStart(d, "site", v, nil) || matchesServiceStart(d, "worker", v, nil) ||
		matchesServiceStart(d, "site", v, []api.GraphValue{{Name: "service", Value: other}}) {
		t.Fatal("wrong entry, substitution or default")
	}
	d.Nodes[1].Parameters[0].Setting = &api.SettingRef{}
	if matchesServiceStart(d, "site", v, nil) {
		t.Fatal("setting default")
	}
	d.Nodes[1].Parameters[0].Setting = nil
	d.Edges = d.Edges[:1]
	if len(servicePins(d)["site"]) > 0 {
		t.Fatal("disconnected node")
	}
}

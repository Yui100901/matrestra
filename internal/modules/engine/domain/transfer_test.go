package domain

import (
	"testing"

	"github.com/Yui100901/matrestra/api"
)

func TestCheckNamedBuildProductBeforeDispatch(t *testing.T) {
	product := api.BuildProduct{Name: "ui", Kind: "directory", Path: "dist"}
	field := api.GraphPort{Name: "site", Kind: "artifact", Product: &product}
	if !SafePort(field) {
		t.Fatal("valid product")
	}
	for _, path := range []string{"../elsewhere", "./dist", "/absolute", "secret=bad", "a\\b"} {
		bad := product
		bad.Path = path
		if SafePort(api.GraphPort{Name: "site", Kind: "artifact", Product: &bad}) {
			t.Fatal("unsafe product", path)
		}
	}
	if validPorts([]api.GraphPort{field}) {
		t.Fatal("only entry may declare artifact constraints")
	}
	parent := api.GraphPlan{Draft: api.GraphDraft{Nodes: []api.GraphNode{
		{ID: "producer", Type: "delivery.shell"},
		{ID: "end", Type: "engine.end", Inputs: []api.GraphInput{{Name: "download", From: "producer", Port: api.ProductPort("ui")}}},
	}}}
	child := api.GraphPlan{Draft: api.GraphDraft{Nodes: []api.GraphNode{
		{ID: "deploy", Type: "engine.start", Parameters: []api.GraphPort{field}},
	}}}
	r := api.RuleSpec{Entry: "deploy", Artifact: &api.ArtifactBinding{End: "end", Output: "download", Parameter: "site"}}
	if !CompatibleProducts(parent, child, r) {
		t.Fatal("matching named port")
	}
	parent.Draft.Nodes[1].Inputs[0].Port = api.ProductPort("other")
	if CompatibleProducts(parent, child, r) {
		t.Fatal("named product substitution")
	}
}

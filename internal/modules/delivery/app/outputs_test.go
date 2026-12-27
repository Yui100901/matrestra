package app

import (
	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"testing"
)

func TestProductBindingRepairLocations(t *testing.T) {
	optional := contract.OutputUse{Port: "artifact", Optional: true, Node: "end", Input: "main"}
	if issues := missingOutputs(api.BuildProfile{}, []contract.OutputUse{optional}); len(issues) != 0 {
		t.Fatal("legacy optional", issues)
	}
	p := api.BuildProfile{Aliases: &api.BuildAliases{Artifact: "deleted", Secondary: "docs"}, Products: []api.BuildProduct{{Name: "renamed"}, {Name: "docs"}}}
	uses := []contract.OutputUse{optional, {Port: "secondary"}, {Port: api.ProductPort("renamed")}, {Port: "value"}, {Port: api.ProductPort("previous"), Node: "deploy", Input: "artifact"}}
	issues := missingOutputs(p, uses)
	if len(issues) != 2 || issues[0].Field != "inputs.main" || issues[1].Node != "deploy" || issues[1].Field != "inputs.artifact" {
		t.Fatal(issues)
	}
	if values := BuildOutputs(api.BuildResult{Status: "failed", Artifacts: []string{"partial"}}); len(values) != 0 {
		t.Fatal("failed output")
	}
	if values := BuildOutputs(api.BuildResult{Status: "success", Aliases: p.Aliases, ProductNames: []string{"a", "b"}, Artifacts: []string{"one"}}); len(values) != 0 {
		t.Fatal("partial output")
	}
}

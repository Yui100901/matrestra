package app

import (
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

func TestCatalogNodeLabelRequiresExactProjection(t *testing.T) {
	obj := api.Object{ID: "lamp", Revision: 4, Scope: api.Scope{
		Project: "inventory", Environment: "device", Node: "lamp", Object: "lamp",
	}}
	node := module.Target{Space: "east", Object: obj, DisplayName: "101 室左侧灯"}
	readable := map[string]module.Target{node.ID: node}
	live := module.Target{Space: "east", Object: obj, ProjectionOwner: "nodes", ProjectionKind: "device", DisplayName: "wrong"}
	p := module.ObjectProvider{Read: "catalog.read"}
	if nodeLabel("catalog", p, live, readable) != node.DisplayName {
		t.Fatal("use the authorized live name")
	}
	if nodeLabel("catalog", p, live, nil) != "" || nodeLabel("unrelated", p, live, readable) != "" {
		t.Fatal("unverified label")
	}
	for name, mutate := range map[string]func(*module.Target){
		"source":      func(v *module.Target) { v.ProjectionOwner = "services" },
		"category":    func(v *module.Target) { v.ProjectionKind = "server" },
		"retired":     func(v *module.Target) { v.ProjectionOwner, v.ProjectionKind = "", "" },
		"space":       func(v *module.Target) { v.Space = "west" },
		"project":     func(v *module.Target) { v.Scope.Project = "other" },
		"environment": func(v *module.Target) { v.Scope.Environment = "server" },
		"node":        func(v *module.Target) { v.Scope.Node = "other" },
		"object":      func(v *module.Target) { v.Scope.Object = "other" },
		"stale":       func(v *module.Target) { v.Revision-- },
	} {
		v := live
		mutate(&v)
		if nodeLabel("catalog", p, v, readable) != "" {
			t.Errorf("%s mismatch exposed a name", name)
		}
	}
}

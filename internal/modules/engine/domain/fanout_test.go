package domain

import (
	"slices"
	"testing"

	"github.com/Yui100901/matrestra/api"
)

func sampleFanout() api.FanoutSpec {
	return api.FanoutSpec{ProjectID: "project", Name: "Release", Profile: "linux@1", Repository: true, LockID: "LOCK", Routes: []api.FanoutRoute{
		{Name: "app", Product: api.BuildProduct{Name: "program", Kind: "file", Path: "bin/app"}, Targets: []string{"a@1", "b@1", "c@2"}, Batch: 2},
		{Name: "web", Product: api.BuildProduct{Name: "site", Kind: "directory", Path: "public"}, Targets: []string{"d@3"}, Batch: 1},
	}}
}

func TestFanoutIndependentDrafts(t *testing.T) {
	v := sampleFanout()
	v.Routes = append(v.Routes, api.FanoutRoute{Name: "mirror", Product: v.Routes[1].Product, Targets: []string{"mirror@1"}, Batch: 1})
	f, ok := FanoutDrafts(v)
	if !ok || len(f.Deploy) != 3 || len(f.Build.Nodes) != 3 {
		t.Fatal(f, ok)
	}
	start, build, end := f.Build.Nodes[0], f.Build.Nodes[1], f.Build.Nodes[2]
	if !slices.Equal(start.Sources, []string{"MANUAL"}) || *start.Parameters[0].Default != v.LockID || *build.Inputs[0].Value != v.Profile || len(end.Outputs) != 2 {
		t.Fatal(f.Build)
	}
	if end.Inputs[0].Port != api.ProductPort("program") || end.Inputs[1].Port != api.ProductPort("site") {
		t.Fatal(end.Inputs)
	}
	for i, r := range v.Routes {
		d := f.Deploy[i]
		entry := d.Nodes[0]
		if !slices.Equal(entry.Sources, []string{"MANUAL", "UPSTREAM"}) || len(entry.Parameters) != 1 || *entry.Parameters[0].Product != r.Product || entry.Parameters[0].Default != nil {
			t.Fatal(entry)
		}
		var pins []string
		for _, n := range d.Nodes {
			switch n.Type {
			case "delivery.deploy":
				if n.Inputs[0].Port != "artifact" || n.Inputs[0].From != entry.ID {
					t.Fatal(n)
				}
				pins = append(pins, *n.Inputs[1].Value)
			case "engine.start", "engine.end", "engine.parallel", "engine.join":
			default:
				t.Fatal("unexpected executable", n.Type)
			}
		}
		if !slices.Equal(pins, r.Targets) {
			t.Fatal(pins, r.Targets)
		}
	}
	d := f.Deploy[0]
	if !slices.Contains(d.Edges, api.GraphEdge{From: "join1", To: "deploy3"}) || len(d.Nodes[len(d.Nodes)-1].Outputs) != 0 {
		t.Fatal(d)
	}
}

func TestFanoutRejectsAmbiguousMapping(t *testing.T) {
	for i, mutate := range []func(*api.FanoutSpec){
		func(v *api.FanoutSpec) { v.Routes = v.Routes[:1] },
		func(v *api.FanoutSpec) { v.Routes[1].Name = v.Routes[0].Name },
		func(v *api.FanoutSpec) { v.Routes[1].Product = v.Routes[0].Product },
		func(v *api.FanoutSpec) { v.Routes[1].Product.Path = "../other" },
		func(v *api.FanoutSpec) { v.Routes[1].Product.Name = v.Routes[0].Product.Name },
		func(v *api.FanoutSpec) { v.Routes[1].Targets[0] = v.Routes[0].Targets[1] },
		func(v *api.FanoutSpec) { v.Repository = false },
		func(v *api.FanoutSpec) { v.Routes[1].Batch = 0 },
		func(v *api.FanoutSpec) { v.Routes[0].Targets = nil },
	} {
		v := sampleFanout()
		mutate(&v)
		if d, ok := FanoutDrafts(v); ok || len(d.Deploy) != 0 {
			t.Fatal(i, d)
		}
	}
}

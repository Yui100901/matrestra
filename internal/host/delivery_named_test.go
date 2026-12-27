//go:build delivery || containers || complete

package host

import (
	"crypto/rand"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	delivery "github.com/Yui100901/matrestra/internal/modules/delivery/app"
	spec "github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/modules/engine/domain"
)

func namedBuildPlan(p api.BuildProfile, ports ...string) api.GraphDraft {
	d := graphSequence(buildNode(p, "make"))
	for i, port := range ports {
		name := fmt.Sprintf("selected%d", i)
		d.Nodes[2].Outputs = append(d.Nodes[2].Outputs, api.GraphPort{Name: name, Kind: "artifact", Required: true})
		d.Nodes[2].Inputs = append(d.Nodes[2].Inputs, api.GraphInput{Name: name, From: "make", Port: port})
	}
	return d
}

// No live engine or SSH required. Bind the 83rd product, plus a product
// whose alias would be sensitive if reused directly as a parameter.
func TestNamedProductPlanAndLookup(t *testing.T) {
	registry, err := domain.NewRegistry(spec.Shell())
	if err != nil {
		t.Fatal(err)
	}
	p := api.BuildProfile{ID: rand.Text(), Revision: 2}
	result := api.BuildResult{ID: rand.Text(), Status: "success", Aliases: &api.BuildAliases{Artifact: "n1", Secondary: "n0"}}
	for i := range 83 {
		result.ProductNames = append(result.ProductNames, fmt.Sprintf("n%d", i))
		result.Artifacts = append(result.Artifacts, rand.Text())
	}
	result.ProductNames[26] = "access_token"
	d := namedBuildPlan(p, api.ProductPort("n82"), api.ProductPort("access_token"), "artifact", "secondary")
	plan, issues := registry.Compile(d)
	if len(issues) != 0 || !registry.Available(plan) {
		t.Fatal("named plan", issues)
	}
	execute := func(r api.BuildResult, planned api.GraphPlan) []api.GraphValue {
		t.Helper()
		x := domain.Begin(planned, "entry", nil)
		jobs, _ := x.Advance(planned, time.Now())
		if len(jobs) != 1 {
			t.Fatal("missing build", x)
		}
		if err := x.Accept(planned, jobs[0], domain.Result{Status: "success", Outputs: delivery.BuildOutputs(r)}); err != nil {
			t.Fatal(err)
		}
		_, status := x.Advance(planned, time.Now())
		if status != "success" || !registry.Available(planned) {
			t.Fatal("changed plan or failed binding", status, x.Step("make").Reason)
		}
		return x.Step("end").Outputs
	}
	got := execute(result, plan)
	for i, n := range []int{82, 26, 1, 0} {
		if got[i].Value != result.Artifacts[n] {
			t.Fatal("wrong binding", i)
		}
	}
	old, issues := registry.Compile(namedBuildPlan(p, "artifact", "secondary"))
	if len(issues) != 0 {
		t.Fatal(issues)
	}
	result.ProductNames, result.Aliases, result.Artifacts = nil, nil, result.Artifacts[:2]
	if v := execute(result, old); v[1].Value != result.Artifacts[1] || v[0].Value != result.Artifacts[0] {
		t.Fatal("legacy positions")
	}
	for _, bad := range []string{"product__id", "product_N_id", "product_migrate", "product_migrate_id_suffix", "product_" + strings.Repeat("a", 41) + "_id"} {
		if _, issues := registry.Compile(namedBuildPlan(p, bad)); len(issues) == 0 {
			t.Fatal("invalid dynamic port", bad)
		}
	}
	d.Nodes[2].Outputs[0].Kind = "text"
	if _, issues := registry.Compile(d); len(issues) == 0 {
		t.Fatal("artifact cast to text")
	}
}

func TestOptInP4NamedProducts(t *testing.T) {
	b := newBuildLab(t, []string{"build", "test"}, "delivery.artifacts", "delivery.deploy", "delivery.targets")
	b.policy("test", "test", "")
	p := b.profile(t, api.BuildProfile{Name: "按名称交付", Products: []api.BuildProduct{
		{Name: "backend", Kind: "file", Path: "server"}, {Name: "site", Kind: "directory", Path: "public"},
		{Name: "migrate", Kind: "file", Path: "tools/migrate"}, {Name: "notes", Kind: "file", Path: "notes"},
	}, Script: "set -eu\nmkdir public tools\nprintf main >server\nprintf html >public/index\nprintf upgrade >tools/migrate\nprintf version >notes"})
	selectOutputs := func(p api.BuildProfile) api.GraphDraft {
		return namedBuildPlan(p, "artifact", "secondary", api.ProductPort("migrate"), api.ProductPort("notes"))
	}
	verify := func(p api.BuildProfile, deploy bool) {
		t.Helper()
		run := b.run(t, selectOutputs(p))
		if run.Run.Status != "success" || len(run.Steps[2].Outputs) != 4 {
			t.Fatal("incomplete build", run.Run.Status)
		}
		for i, input := range run.Steps[2].Outputs {
			entry, err := b.svc.Verify(b.actor, api.ArtifactRef{ID: input.Value, ProjectID: p.ProjectID})
			want := []string{"backend", "site", "migrate", "notes"}[i]
			if err != nil || !entry.Valid || entry.Product.Name != want {
				t.Fatal("retargeted", want, err)
			}
			if !deploy || i < 2 {
				continue
			}
			name := "named" + strings.ToLower(rand.Text())
			dst := b.target(t, "test", name)
			ref := b.schedule(t, dst, entry.Artifact)
			b.worker.Cycle(t.Context())
			installed := b.deployment(t, ref, "success")
			expected := []string{"upgrade", "version"}[i-2]
			if installed.After.Digest != entry.Digest || b.readCurrent(t, "test", name, "") != expected {
				t.Fatal("wrong payload", want)
			}
			t.Log("verified product", i+1, want, entry.Digest)
		}
	}
	ref := p.ID + "@1"
	q := api.BuildProductQuery{Profiles: []string{ref, ref, p.ID + "@2", rand.Text() + "@1"}}
	list, err := b.svc.BuildProducts(b.actor, q)
	if err != nil || len(list) != 1 || list[0].Profile != ref || !slices.Equal(list[0].Products, p.Products) {
		t.Fatal("incomplete visible products", err)
	}
	_, reader, _ := b.operator(t, "reader", "projects.read", "delivery.read")
	if denied, err := b.svc.BuildProducts(reader, q); err != nil || len(denied) > 0 {
		t.Fatal("unexpected products", err)
	}
	verify(p, true)
	slices.Reverse(p.Products)
	p.Aliases = &api.BuildAliases{Artifact: "notes", Secondary: "migrate"}
	p = b.profile(t, p)
	if p.Aliases == nil || p.Aliases.Artifact != "backend" || p.Aliases.Secondary != "site" {
		t.Fatal("client changed system aliases")
	}
	verify(p, false)
	p.Products[1].Name = "renamed"
	p.Products = p.Products[:3]
	p = b.profile(t, p)
	preview, err := b.graph.Preview(b.actor, api.SaveGraph{Draft: selectOutputs(p)})
	if err != nil || preview.Plan != nil || len(preview.Issues) != 2 {
		t.Fatal("stale bindings", err, preview.Issues)
	}
	for _, field := range []string{"inputs.selected0", "inputs.selected2"} {
		if !slices.ContainsFunc(preview.Issues, func(v api.GraphIssue) bool { return v.Node == "end" && v.Field == field }) {
			t.Fatal("missing repair location", field)
		}
	}
	t.Log("reorder retained both aliases; deleted and renamed outputs failed preview at their consumers")
}

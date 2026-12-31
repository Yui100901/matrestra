package host

import (
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine"
	"github.com/Yui100901/matrestra/internal/platform/search"
)

func TestBusinessSearchProductsAndLicenses(t *testing.T) {
	h := licenseFixture(t)
	issued := h.writeLicense(t, h.issueChange(1))
	r := &search.Registry{Runtime: h.runtime()}
	r.RegisterNames("products", h.products.ProductNames)
	r.Register("products", h.products.FindProducts, "product", "version")
	r.Register("licenses", h.licensing.FindLicenses, "license")
	_, both, _ := h.operator(t, "browsecommercial", "products.read", "licenses.read")
	hit := lookup(t, r, both, api.ResourceQuery{Keyword: "授权产品"}, 3)
	if hit.Items[0].ID != h.productA.ID {
		t.Fatal(hit)
	}
	v := lookup(t, r, both, api.ResourceQuery{Keyword: "授权产品 2.0", Kind: "version"}, 1).Items[0]
	if v.ID != h.releaseA || v.ParentID != h.productA.ID {
		t.Fatal(v)
	}
	key := lookup(t, r, h.seller, api.ResourceQuery{Keyword: issued.IDs[0]}, 1).Items[0]
	if key.Parent != "" || key.ParentID != h.productA.ID || key.Kind != "license" {
		t.Fatal("license leaked product title", key)
	}
	lookup(t, r, h.seller, api.ResourceQuery{Keyword: "授权产品"}, 0)
	lookup(t, r, both, api.ResourceQuery{Keyword: issued.Keys[0].Key}, 0)
	lookup(t, r, both, api.ResourceQuery{Keyword: h.license(t, issued.IDs[0]).Hint}, 0)
	lookup(t, r, h.manager, api.ResourceQuery{Keyword: issued.IDs[0]}, 0)
}

func TestBusinessSearchGraphsAndPlans(t *testing.T) {
	h := featureFixture(t, engine.Bundle)
	_, actor, _ := h.operator(t, "graphowner", "engine.create", "engine.read", "engine.edit", "engine.publish")
	graphs := graphService(t, h)
	graph := publishGraph(t, graphs, actor, graphExample())
	r := &search.Registry{Runtime: h.runtime()}
	r.Register("engine", graphs.FindGraphs, "graph")
	if hit := lookup(t, r, actor, api.ResourceQuery{Keyword: "计算 流程"}, 1).Items[0]; hit.ID != graph.ID || hit.Status != "published" {
		t.Fatal(hit)
	}

	o := operations(t)
	d := sampleOps()
	d.Cron, d.Zone, d.Missed = "* * * * *", "Asia/Shanghai", "skip"
	id := applyOps(t, o.svc, o.actor, api.OpsChange{Action: "save", Definition: d}).PlanID
	registry := &search.Registry{Runtime: o.runtime()}
	registry.Register("ops", o.svc.FindPlans, "plan")
	plan := lookup(t, registry, o.actor, api.ResourceQuery{Keyword: "分批验证"}, 1).Items[0]
	if plan.ID != id {
		t.Fatal(plan)
	}
	lookup(t, registry, o.actor, api.ResourceQuery{Keyword: "uptime"}, 0)
	_, other, _ := o.operator(t, "anotheroperator", "ops.read")
	lookup(t, registry, other, api.ResourceQuery{Keyword: id}, 0)
}

func TestBusinessSearchDelivery(t *testing.T) {
	h := newDelivery(t, "delivery.artifacts")
	me, err := h.s.Me(h.actor)
	if err != nil {
		t.Fatal(err)
	}
	registry := &search.Registry{Runtime: h.runtime()}
	registry.RegisterNames("projects", h.service.ProjectNames)
	registry.Register("delivery", h.svc.FindRepositories, "repository")
	registry.Register("delivery", h.svc.FindArtifacts, "artifact")
	oldest := h.seedArtifact(t, me.Space.ID, 60)
	for range 51 {
		h.seedArtifact(t, me.Space.ID, 0)
	}
	p := lookup(t, registry, h.actor, api.ResourceQuery{Keyword: "demo app", Limit: 5}, 53)
	if len(p.Items) != 5 {
		t.Fatal(p)
	}
	denied := api.ResourceQuery{Keyword: oldest.ID}
	_, reader, _ := h.operator(t, "repositories", "projects.read", "delivery.read")
	lookup(t, registry, reader, denied, 0)
	repo := lookup(t, registry, reader, api.ResourceQuery{Keyword: "demo app"}, 1).Items[0]
	if repo.ID != "app" || repo.Kind != "repository" {
		t.Fatal(repo)
	}
	lookup(t, registry, reader, api.ResourceQuery{Keyword: "local"}, 0)
	item := lookup(t, registry, h.actor, denied, 1).Items[0]
	if item.Kind != "artifact" || item.ParentID != oldest.ProjectID {
		t.Fatal(item)
	}
	exact := api.ArtifactQuery{ProjectID: item.ParentID, ID: item.ID}
	page, err := h.svc.Artifacts(h.actor, exact)
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != oldest.ID || page.More {
		t.Fatal(err, page)
	}
	exact.Offset = 1
	if _, err := h.svc.Artifacts(h.actor, exact); err == nil {
		t.Fatal("invalid offset")
	}
	lookup(t, registry, h.ctx, api.ResourceQuery{Keyword: "demo"}, 0)
}

func TestBusinessSearchContainerRecord(t *testing.T) {
	h := newContainerLab(t, "test")
	registry := &search.Registry{Runtime: h.roleLab.runtime()}
	registry.RegisterNames("projects", h.projectLab.service.ProjectNames)
	registry.Register("containers", h.service.FindContainers, "container")
	plan := h.capture(t)
	lookup(t, registry, h.actor, api.ResourceQuery{Keyword: plan.ID}, 0)
	queued := h.apply(t, plan, h.actor, "execute")
	hit := lookup(t, registry, h.actor, api.ResourceQuery{Keyword: strings.Repeat("c", 64)}, 1).Items[0]
	if hit.ID != queued.ID || hit.ParentID != queued.ProjectID {
		t.Fatal(hit)
	}
	_, noArtifacts, _ := h.operator(t, "norecord", "projects.read", "delivery.read", "containers.read")
	lookup(t, registry, noArtifacts, api.ResourceQuery{Keyword: queued.ID}, 0)
}

func TestBusinessSearchImages(t *testing.T) {
	h := newContainerLab(t, "test")
	r := &search.Registry{Runtime: h.roleLab.runtime()}
	r.RegisterNames("projects", h.projectLab.service.ProjectNames)
	r.Register("containers", h.service.FindImages, "image")
	q := api.ResourceQuery{Keyword: "stable", Kind: "image"}
	lookup(t, r, h.actor, q, 0)
	for _, ref := range []api.ContainerTarget{h.source, h.destination, h.source} {
		if _, err := h.service.Inventory(h.actor, ref); err != nil {
			t.Fatal(err)
		}
	}
	// Even a successful search must never consult Docker or SSH.
	h.service.Connect = nil
	image := fixtureImage().Pin("linux/amd64")
	for _, word := range []string{"sTabLe", "project/app", image.ID, image.Manifest, "Docker 镜像"} {
		q.Keyword = word
		got := lookup(t, r, h.actor, q, 2)
		a, b := got.Items[0], got.Items[1]
		if a.ID != image.ID || b.ID != image.ID || a.ParentID != h.source.ProjectID ||
			a.Name != "registry.example/project/app:stable" || a.TargetID == b.TargetID ||
			a.TargetID == "" || b.TargetID == "" || a.Status != "inventoried" {
			t.Fatal("missing or ambiguous inventory", got)
		}
	}
	q.Limit = 1
	first := lookup(t, r, h.actor, q, 2)
	q.Offset = 1
	second := lookup(t, r, h.actor, q, 2)
	if first.Items[0].TargetID == second.Items[0].TargetID {
		t.Fatal("repeated image across pages")
	}
	q.Offset = 0
	lookup(t, r, h.reviewer, q, 0)
	lookup(t, r, h.admin, q, 0)
	h.service.Policies[1].Revision++
	if got := lookup(t, r, h.actor, q, 1); got.Items[0].TargetID != h.source.TargetID {
		t.Fatal("stale target retained", got)
	}
	if err := h.s.Withdraw(h.admin, withdraw(h.role)); err != nil {
		t.Fatal(err)
	}
	lookup(t, r, h.actor, q, 0)
	h.now = h.now.Add(15 * time.Minute)
	lookup(t, r, h.actor, q, 0)
}

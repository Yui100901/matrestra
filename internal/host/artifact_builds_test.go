package host

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func TestBuildBundleSearchAndTrigger(t *testing.T) {
	h := newDelivery(t, "projects.manage", "engine.create", "engine.edit", "engine.run", "engine.publish", "engine.rules", "engine.read", "delivery.artifacts")
	g := graphService(t, h.roleLab)
	g.CheckProject = h.service.CheckGraphProject
	g.CheckArtifact = h.svc.CheckGraphArtifact
	h.svc.Graph = g
	ctx := h.actor
	project := h.set.ProjectID
	me, err := h.s.Me(ctx)
	if err != nil {
		t.Fatal(err)
	}
	space := me.Space.ID
	publish := func(name, source string, ports []api.GraphPort) api.GraphRef {
		t.Helper()
		end := api.GraphNode{ID: "done", Type: "engine.end", Version: 1}
		for _, p := range ports {
			p.Product = nil
			end.Outputs = append(end.Outputs, p)
			end.Inputs = append(end.Inputs, api.GraphInput{Name: p.Name, From: "entry", Port: p.Name})
		}
		d := api.GraphDraft{Nodes: []api.GraphNode{{ID: "entry", Type: "engine.start", Version: 1, Sources: []string{source}, Parameters: ports}, end}, Edges: []api.GraphEdge{{From: "entry", To: "done"}}}
		saved, err := g.Save(ctx, api.SaveGraph{Name: name, Draft: d, ProjectID: project})
		if err != nil {
			t.Fatal(err)
		}
		preview, err := g.Preview(ctx, api.SaveGraph{ID: saved.ID, Revision: saved.Revision, Name: name, Draft: d})
		if err != nil || preview.Plan == nil {
			t.Fatal(err, preview.Issues)
		}
		v, err := g.Publish(ctx, api.PublishGraph{ID: saved.ID, Revision: saved.Revision, Digest: preview.Plan.Digest})
		if err != nil {
			t.Fatal(err)
		}
		return api.GraphRef{ID: saved.ID, Version: v.Version}
	}
	app := api.BuildProduct{Name: "app", Kind: "file", Path: "app"}
	web := api.BuildProduct{Name: "web", Kind: "file", Path: "site"}
	parent := publish("Release_100%", "MANUAL", []api.GraphPort{{Name: "a", Kind: "artifact"}, {Name: "b", Kind: "artifact"}})
	child := publish("deploy", "UPSTREAM", []api.GraphPort{{Name: "api", Kind: "artifact", Required: true, Product: &app}, {Name: "ui", Kind: "artifact", Required: true, Product: &web}})
	v := api.RuleSpec{Entry: "entry", GraphID: child.ID, Version: child.Version, Source: "UPSTREAM", Upstream: parent,
		Artifacts: []api.ArtifactBinding{{End: "done", Output: "a", Parameter: "api"}, {End: "done", Output: "b", Parameter: "ui"}}}
	for _, bad := range []api.RuleSpec{
		func() api.RuleSpec { b := v; b.Artifact = &v.Artifacts[0]; return b }(),
		func() api.RuleSpec {
			b := v
			b.Artifacts = []api.ArtifactBinding{v.Artifacts[0], v.Artifacts[0]}
			return b
		}(),
		func() api.RuleSpec { b := v; b.Inputs = []api.GraphValue{{Name: "api", Value: rand.Text()}}; return b }(),
		func() api.RuleSpec {
			b := v
			b.Artifacts = []api.ArtifactBinding{v.Artifacts[0], {End: "entry", Output: "b", Parameter: "ui"}}
			return b
		}(),
	} {
		if trial, err := g.Trial(ctx, bad); err != nil || trial.Allowed {
			t.Fatal("unsafe mapping", trial, err)
		}
	}
	if trial, err := g.Trial(ctx, v); err != nil || !trial.Allowed {
		t.Fatal(trial, err)
	}
	rules := ruleLab{roleLab: h.roleLab, svc: g, operatorCtx: ctx, space: space, binding: h.role}
	enabled := rules.enable(t, v)
	w := work.NewWorker(h.bus)
	g.Register(w)
	w.OnError = func(err error) { t.Error(err) }
	var guard contract.Task
	var valid string
	for _, test := range []string{"missing", "mismatch", "other run", "success"} {
		left := h.seedArtifact(t, space, 1)
		right := h.seedArtifact(t, space, 1)
		inputs := []api.GraphValue{{Name: "a", Value: left.ID}}
		if test != "missing" {
			inputs = append(inputs, api.GraphValue{Name: "b", Value: right.ID})
		}
		run, err := g.Start(ctx, api.StartGraph{GraphRef: parent, Key: rand.Text(), Entry: "entry", Inputs: inputs})
		if err != nil || run.Status != "success" {
			t.Fatal(run, err)
		}
		for i, id := range []string{left.ID, right.ID} {
			product, origin := app, run.ID
			if i > 0 && test != "mismatch" {
				product = web
			}
			if i > 0 && test == "other run" {
				origin = rand.Text()
			}
			err = h.db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
				_, err := tx.ExecContext(ctx, `UPDATE delivery_artifacts SET metadata=json_set(CAST(metadata AS TEXT),'$.runId',?,'$.graphId',?,'$.version',?,'$.product.name',?,'$.product.path',?) WHERE space_id=? AND id=?`,
					origin, parent.ID, parent.Version, product.Name, product.Path, space, id)
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
		}
		w.Cycle(ctx)
		runs, err := g.History(ctx, child)
		if err != nil {
			t.Fatal(err)
		}
		if test != "success" {
			if len(runs) != 0 {
				t.Fatalf("%s partially dispatched: %+v", test, runs)
			}
			continue
		}
		valid = run.ID
		if len(runs) != 1 || runs[0].Parent != valid || runs[0].Status != "success" {
			t.Fatal(runs)
		}
		guard = contract.Task{Actor: access.Subject{Space: space}, Run: runs[0], Parameters: []api.GraphValue{{Name: "api", Value: left.ID}, {Name: "ui", Value: right.ID}}}
	}
	check := func(task contract.Task, id string, allow bool) {
		t.Helper()
		err := h.db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error { return g.GuardArtifact(ctx, tx, task, id) })
		if allow && err != nil || !allow && !errors.Is(err, access.ErrDenied) {
			t.Fatal("receipt guard", allow, err)
		}
	}
	for _, item := range guard.Parameters {
		check(guard, item.Value, true)
	}
	check(guard, rand.Text(), false)
	incomplete := guard
	incomplete.Parameters = incomplete.Parameters[:1]
	check(incomplete, incomplete.Parameters[0].Value, false)
	rules.change(t, api.RuleChange{Action: "disable", RuleRef: enabled.RuleRef})
	check(guard, guard.Parameters[0].Value, false)
	q := api.ArtifactBuildQuery{ProjectID: project, Products: []api.BuildProduct{app, web}, Search: "release_100%"}
	page, err := h.svc.ArtifactBuilds(ctx, q)
	if err != nil || len(page.Items) != 4 {
		t.Fatal("search by name", page, err)
	}
	q.Search = valid
	page, err = h.svc.ArtifactBuilds(ctx, q)
	if err != nil || len(page.Items) != 1 || page.Items[0].RunID != valid {
		t.Fatal("search by run", page, err)
	}
	q.Search, q.RunID = "", valid
	page, err = h.svc.ArtifactBuilds(ctx, q)
	if err != nil || len(page.Artifacts) != 2 {
		t.Fatal("same build", page, err)
	}
	q.Products = []api.BuildProduct{web}
	page, err = h.svc.ArtifactBuilds(ctx, q)
	if err != nil || len(page.Artifacts) != 1 || page.Artifacts[0].Product != web {
		t.Fatal("unrelated output", page, err)
	}
	// A failed verification must be excluded even if the record remains.
	err = h.db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO delivery_checks(space_id,artifact_id,id,at,actor,action,valid) VALUES(?,?,?,?,?,?,?)",
			space, page.Artifacts[0].ID, rand.Text(), h.bus.Now().UnixMilli(), me.Member.ID, "verify", false)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if filtered, err := h.svc.ArtifactBuilds(ctx, q); err != nil || len(filtered.Artifacts) != 0 {
		t.Fatal("failed check matched", filtered, err)
	}
	_, viewer, _ := h.operator(t, "viewer", "projects.read", "delivery.read", "delivery.artifacts")
	if page, err := h.svc.ArtifactBuilds(viewer, q); !errors.Is(err, access.ErrDenied) || len(page.Items) != 0 {
		t.Fatal("graph permission", page, err)
	}
	q.RunID = ""
	if page, err := h.svc.ArtifactBuilds(viewer, q); err != nil || len(page.Items) != 0 {
		t.Fatal("graph search permission", page, err)
	}
}

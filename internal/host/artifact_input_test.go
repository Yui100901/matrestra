//go:build delivery || containers || complete

package host

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	graphs "github.com/Yui100901/matrestra/internal/modules/engine/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func artifactLocator(t *testing.T) (*transferLab, *graphs.Service) {
	t.Helper()
	h := newTransfers(t, "test", "projects.manage", "projects.settings", "projects.settings_edit", "engine.create", "engine.read", "engine.run", "engine.edit", "engine.publish")
	g := graphService(t, h.roleLab)
	g.CheckProject = h.service.CheckGraphProject
	g.CheckArtifact = h.svc.CheckGraphArtifact
	g.ArtifactSource = h.svc.ArtifactSource
	g.ResolveSetting = h.service.ResolveSetting
	if err := g.Install(graphs.Provider{Spec: domain.Deploy(), Handler: deployStep{h.svc}}); err != nil {
		t.Fatal(err)
	}
	h.svc.Graph = g
	return h, g
}

func publishArtifactEntry(t *testing.T, h *transferLab, g *graphs.Service, q api.SaveGraph) api.GraphRef {
	t.Helper()
	if q.ID == "" {
		q.ProjectID = h.file.ProjectID
	}
	summary, err := g.Save(h.actor, q)
	if err != nil {
		t.Fatal(q.Name, "save", err)
	}
	preview, err := g.Preview(h.actor, api.SaveGraph{ID: summary.ID, Revision: summary.Revision, Name: q.Name, Draft: q.Draft})
	if err != nil || preview.Plan == nil {
		t.Fatal(q.Name, "preview", preview.Issues, err)
	}
	release, err := g.Publish(h.actor, api.PublishGraph{ID: summary.ID, Revision: summary.Revision, Digest: preview.Plan.Digest})
	if err != nil {
		t.Fatal(q.Name, "publish", err)
	}
	return api.GraphRef{ID: summary.ID, Version: release.Version}
}

func TestArtifactInputPinnedLaunch(t *testing.T) {
	h, g := artifactLocator(t)
	ctx := h.actor
	pin := h.target.ID + "@1"
	app := api.BuildProduct{Name: "app", Path: "app", Kind: "file"}
	q := api.SaveGraph{Name: "deploy", Draft: api.GraphDraft{Nodes: []api.GraphNode{
		{ID: "entry", Type: "engine.start", Version: 1, Sources: []string{"MANUAL"}, Parameters: []api.GraphPort{{Name: "binary", Kind: "artifact", Product: &app, Required: true}}},
		{ID: "send", Type: "delivery.deploy", Version: 1, Inputs: []api.GraphInput{{Name: "target", Value: &pin}, {Name: "artifact", From: "entry", Port: "binary"}}},
		{ID: "done", Type: "engine.end", Version: 1},
	}, Edges: []api.GraphEdge{{From: "entry", To: "send"}, {From: "send", To: "done"}}}}
	graph := publishArtifactEntry(t, h, g, q)
	app.Path = "other"
	q.Name = "different product"
	publishArtifactEntry(t, h, g, q)
	app.Path = "app"
	q.Name = "automation only"
	q.Draft.Nodes[0].Sources = []string{"UPSTREAM"}
	publishArtifactEntry(t, h, g, q)
	q.Draft.Nodes[0].Sources = []string{"MANUAL"}
	q.Name = "obsolete service pin"
	pin = h.target.ID + "@2"
	publishArtifactEntry(t, h, g, q)
	pin = h.target.ID + "@1"
	items, err := g.ArtifactInputs(ctx, h.file)
	if err != nil || len(items.Items) != 1 {
		t.Fatal("matching releases", items, err)
	}
	selected := items.Items[0]
	if selected.GraphRef != graph || selected.Entry != "entry" || selected.Parameter != "binary" || len(selected.Uses) != 1 || selected.Uses[0] != "delivery.deploy" {
		t.Fatal(selected)
	}
	_, reader, _ := h.operator(t, "reader", "projects.read", "delivery.read", "delivery.artifacts", "engine.read")
	if choices, err := g.ArtifactInputs(reader, h.file); err != nil || len(choices.Items) != 0 {
		t.Fatal("reader", choices, err)
	}
	if _, err := g.ArtifactInputs(ctx, api.ArtifactRef{ProjectID: rand.Text(), ID: h.file.ID}); err == nil {
		t.Fatal("foreign project")
	}
	request := api.ArtifactStart{ArtifactRef: h.file, Parameter: "binary", Digest: items.Artifact.Digest, Plan: selected.Digest}
	start := func(tweak func(*api.StartGraph)) api.StartGraph {
		b := request
		cmd := api.StartGraph{Key: rand.Text(), GraphRef: graph, Entry: selected.Entry, Inputs: []api.GraphValue{{Name: "binary", Value: h.file.ID}}, Artifact: &b}
		if tweak != nil {
			tweak(&cmd)
		}
		return cmd
	}
	for i, change := range []func(*api.StartGraph){
		func(c *api.StartGraph) { c.Artifact.Digest = strings.Repeat("f", 64) },
		func(c *api.StartGraph) { c.Artifact.Plan = "stale" },
		func(c *api.StartGraph) { c.Artifact.ProjectID = rand.Text() },
		func(c *api.StartGraph) { c.Artifact.Parameter = "other" },
		func(c *api.StartGraph) { c.Inputs[0].Value = rand.Text() },
		func(c *api.StartGraph) { c.Entry = "wrong" },
	} {
		if result, err := g.Start(ctx, start(change)); err == nil || result.ID != "" {
			t.Fatal("accepted mismatched request", i, result, err)
		}
	}
	old := h.svc.Use
	h.svc.Use = func(context.Context, *sql.Tx, access.Subject, api.ProjectUse) error { return access.ErrDenied }
	if choices, err := g.ArtifactInputs(ctx, h.file); err != nil || len(choices.Items) != 0 {
		t.Fatal("revoked server", choices, err)
	}
	if _, err := g.Start(ctx, start(nil)); err == nil {
		t.Fatal("revoked server allowed")
	}
	h.svc.Use = old
	// A failed verification after opening the dialog must invalidate the
	// selected source. A successful recheck of this exact item can restore it.
	if err := h.db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO delivery_checks(space_id,artifact_id,id,at,actor,action,valid) VALUES(?,?,?,?,?,?,?)", h.space, h.file.ID, rand.Text(), 1, "operator", "verify", 0)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := g.ArtifactInputs(ctx, h.file); !errors.Is(err, access.ErrConflict) {
		t.Fatal("invalid source offered", err)
	}
	if _, err := g.Start(ctx, start(nil)); err == nil {
		t.Fatal("invalid source allowed")
	}
	if result, err := h.svc.Verify(ctx, h.file); err != nil || !result.Valid {
		t.Fatal("verification", err)
	}
	cmd := start(nil)
	run, err := g.Start(ctx, cmd)
	if err != nil || run.ID == "" || run.GraphID != graph.ID || run.Entry != "entry" || run.Status != "running" {
		t.Fatal(run, err)
	}
	if again, err := g.Start(ctx, cmd); err != nil || again.ID != run.ID {
		t.Fatal("idempotency", again, err)
	}
	q.Name = "replacement"
	q.ID, q.Revision = graph.ID, 1
	publishArtifactEntry(t, h, g, q)
	if _, err := g.Start(ctx, start(nil)); err == nil {
		t.Fatal("old release allowed")
	}
	if h.sends != 0 || h.switches != 0 {
		t.Fatal("probe executed a deployment")
	}
}

func TestArtifactInputRuntimeDestination(t *testing.T) {
	h, g := artifactLocator(t)
	ctx := h.actor
	q := api.SaveGraph{Name: "runtime", Draft: api.GraphDraft{Nodes: []api.GraphNode{
		{ID: "source", Type: "engine.start", Version: 1, Sources: []string{"MANUAL"}, Parameters: []api.GraphPort{{Name: "package", Kind: "artifact", Required: true}, {Name: "destination", Kind: "text", Required: true}}},
		{ID: "send", Type: "delivery.deploy", Version: 1, Inputs: []api.GraphInput{{Name: "target", From: "source", Port: "destination"}, {Name: "artifact", From: "source", Port: "package"}}},
		{ID: "done", Type: "engine.end", Version: 1},
	}, Edges: []api.GraphEdge{{From: "source", To: "send"}, {From: "send", To: "done"}}}}
	graph := publishArtifactEntry(t, h, g, q)
	items, err := g.ArtifactInputs(ctx, h.file)
	if err != nil || len(items.Items) != 1 {
		t.Fatal("no allowed dynamic target", items, err)
	}
	choice := items.Items[0]
	cmd := api.StartGraph{Key: rand.Text(), GraphRef: graph, Entry: choice.Entry, Inputs: []api.GraphValue{{Name: choice.Parameter, Value: h.file.ID}, {Name: "destination", Value: h.target.ID + "@2"}},
		Artifact: &api.ArtifactStart{ArtifactRef: h.file, Parameter: choice.Parameter, Digest: items.Artifact.Digest, Plan: choice.Digest}}
	if _, err := g.Start(ctx, cmd); err == nil {
		t.Fatal("substituted target revision")
	}
	cmd.Key = rand.Text()
	cmd.Inputs[1].Value = h.target.ID + "@1"
	if result, err := g.Start(ctx, cmd); err != nil || result.Status != "running" {
		t.Fatal(result, err)
	}
}

func TestArtifactVersionFilters(t *testing.T) {
	h, g := artifactLocator(t)
	project, ctx := h.file.ProjectID, h.actor
	set, err := h.service.ChangeVariableSet(ctx, api.VariableSetChange{Action: "create", ProjectID: project, Name: "release"})
	if err != nil {
		t.Fatal(err)
	}
	setting := publishSetting(t, h.projectLab, ctx, api.SettingChange{SettingScope: api.SettingScope{ProjectID: project, SetID: set.ID}, Name: "CHANNEL", Kind: "text", Value: "main", Change: "release"})
	q := api.SaveGraph{Name: "build", Draft: api.GraphDraft{Nodes: []api.GraphNode{
		{ID: "entry", Type: "engine.start", Version: 1, Sources: []string{"MANUAL"}, Parameters: []api.GraphPort{{Name: "CHANNEL", Kind: "text", Setting: &setting.SettingRef}}},
		{ID: "done", Type: "engine.end", Version: 1},
	}, Edges: []api.GraphEdge{{From: "entry", To: "done"}}}}
	graph := publishArtifactEntry(t, h, g, q)
	run, err := g.Start(ctx, api.StartGraph{Key: rand.Text(), GraphRef: graph, Entry: "entry"})
	if err != nil {
		t.Fatal(err)
	}
	id := rand.Text()
	pins := []api.RepoPin{{Alias: "a", Ref: "main", Commit: strings.Repeat("a", 40)}, {Alias: "web", Ref: "release", Commit: strings.Repeat("b", 40)}}
	if err := h.db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		for i := range 102 {
			item := api.Artifact{ID: rand.Text(), ProjectID: project, BuildID: rand.Text(), RunID: rand.Text(), Product: api.BuildProduct{Name: "binary", Kind: "file", Path: "out"}, Pins: pins, NodeID: "builder", Environment: "stage"}
			if i == 0 {
				item.ID = id
				item.RunID = run.ID
				item.GraphID = graph.ID
				item.Version = graph.Version
			}
			if i > 50 {
				item.Pins = pins[:1]
			}
			raw, _ := json.Marshal(item)
			if _, err := tx.ExecContext(ctx, "INSERT INTO delivery_artifacts(space_id,project_id,id,build_id,created_at,digest,metadata,content) VALUES(?,?,?,?,?,?,?,?)", h.space, project, item.ID, item.BuildID, i, "", raw, []byte{}); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO delivery_checks(space_id,artifact_id,id,at,actor,action,valid) VALUES(?,?,?,?,?,?,?)", h.space, id, rand.Text(), 1, "operator", "verify", 1)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	lookup := func(f api.ArtifactFilter, offset int) api.ArtifactPage {
		t.Helper()
		p, err := h.svc.Artifacts(ctx, api.ArtifactQuery{ProjectID: project, Filter: &f, Offset: offset})
		if err != nil {
			t.Fatal(f, err)
		}
		return p
	}
	f := api.ArtifactFilter{Product: "InAr", Kind: "file", Environment: "stage", NodeID: "builder", Repository: "web", Commit: "BBBB", Ref: "release"}
	if p := lookup(f, 0); len(p.Items) != 50 || !p.More {
		t.Fatal("first matching page", len(p.Items), p.More)
	}
	if p := lookup(f, 50); len(p.Items) != 1 || p.More || p.Items[0].ID != id || p.Checks[0].State != "verified" {
		t.Fatal("matching last page", p)
	}
	f.Commit = "aaa"
	if p := lookup(f, 0); len(p.Items) > 0 {
		t.Fatal("different source matched")
	}
	for _, x := range []api.ArtifactFilter{{RunID: run.ID}, {SetID: set.ID}, {Verification: "verified"}} {
		if p := lookup(x, 0); len(p.Items) != 1 || p.Items[0].ID != id {
			t.Fatal("missing history", x, len(p.Items))
		}
	}
	if p := lookup(api.ArtifactFilter{Verification: "invalid"}, 0); len(p.Items) != 0 {
		t.Fatal("incorrect latest status")
	}
	_, reader, _ := h.operator(t, "reader", "projects.read", "delivery.read", "delivery.artifacts", "engine.read")
	if _, err := h.svc.Artifacts(reader, api.ArtifactQuery{ProjectID: project, Filter: &api.ArtifactFilter{SetID: set.ID}}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("unauthorized set", err)
	}
	if _, err := h.svc.Artifacts(ctx, api.ArtifactQuery{ProjectID: project, Filter: &api.ArtifactFilter{Commit: "%"}}); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("invalid sha", err)
	}
}

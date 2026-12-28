package host

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestGraphRestoreDraftOnly(t *testing.T) {
	h := automationLab(t)
	s, ctx := h.svc, h.operatorCtx
	ref, spec := h.draft(t, "API", "MANUAL")
	spec.Inputs = []api.GraphValue{}
	h.enable(t, spec)
	rules, err := s.Rules(ctx, ref)
	if err != nil || len(rules.Rules) != 1 || !rules.Rules[0].Enabled {
		t.Fatal("enabled rule", err)
	}
	published, err := s.Version(ctx, ref)
	if err != nil || !published.Available {
		t.Fatal("source", err)
	}
	in := api.RestoreGraph{GraphRef: ref, Revision: 1, Latest: 1, Digest: published.Release.Digest}
	if _, err := s.Restore(ctx, in); !errors.Is(err, access.ErrConflict) {
		t.Fatal("identical content", err)
	}
	draft := graphExample()
	draft.Nodes[0].Label = "新入口"
	if _, err := s.Save(ctx, api.SaveGraph{ID: ref.ID, Name: "新名称", Revision: 1, Draft: draft}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Restore(ctx, in); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale revision", err)
	}
	in.Revision = 2
	_, reader, _ := h.operator(t, "version-reader", "engine.read")
	remote, other := h.account(t, "other-graph")
	otherRef := publishGraph(t, s, ctx, graphExample())
	h.bind(t, remote, h.create(t, "edit-other", "engine.read", "engine.edit"), contract.Scope(otherRef.ID))
	for _, actor := range []context.Context{reader, other} {
		if _, err := s.Restore(actor, in); !errors.Is(err, access.ErrDenied) {
			t.Fatal("need read and edit", err)
		}
	}
	_, editor, _ := h.operator(t, "version-editor", "engine.read", "engine.edit")
	// Editing is sufficient. No publish, trigger or run rights are delegated.
	checked, err := s.Detail(editor, ref)
	if err != nil || !checked.CanRestore || checked.Revision != 2 {
		t.Fatal("editor view", err)
	}
	wrong := in
	wrong.Digest = strings.Repeat("0", 64)
	if _, err := s.Restore(editor, wrong); !errors.Is(err, access.ErrConflict) {
		t.Fatal("digest", err)
	}
	wrong = in
	wrong.ProjectID = "different"
	if _, err := s.Restore(editor, wrong); !errors.Is(err, access.ErrDenied) {
		t.Fatal("wrong project", err)
	}
	wrong = in
	wrong.Version = 0
	if _, err := s.Restore(editor, wrong); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("draft as source", err)
	}
	out, err := s.Restore(editor, in)
	if err != nil || out.ID != ref.ID || out.Name != "新名称" || out.Latest != 1 || out.Revision != 3 {
		t.Fatal("draft restore", err, out)
	}
	restored, err := s.Detail(editor, ref)
	if err != nil || restored.Replaced == nil || restored.Replaced.Revision != 2 || !reflect.DeepEqual(restored.Replaced.Draft, checked.Draft) ||
		!reflect.DeepEqual(restored.Draft, published.Plan.Draft) || !reflect.DeepEqual(restored.Versions, checked.Versions) {
		t.Fatal("checkpoint or versions", err)
	}
	if other, err := s.Detail(reader, ref); err != nil || other.Replaced != nil || other.CanRestore {
		t.Fatal("checkpoint exposed", err)
	}
	if _, err := s.Restore(editor, in); !errors.Is(err, access.ErrConflict) {
		t.Fatal("repeat", err)
	}
	if v, err := s.Version(ctx, ref); err != nil || !reflect.DeepEqual(v, published) {
		t.Fatal("immutable source", err)
	}
	if current, err := s.Rules(ctx, ref); err != nil || !reflect.DeepEqual(current, rules) {
		t.Fatal("changed rule", err)
	}
	if runs, err := s.History(ctx, api.GraphRef{ID: ref.ID}); err != nil || len(runs) != 0 {
		t.Fatal("started run", err)
	}
	if _, err := s.Save(editor, api.SaveGraph{ID: ref.ID, Name: out.Name, Revision: 3, Draft: restored.Replaced.Draft}); err != nil {
		t.Fatal(err)
	}
	if d, err := s.Detail(editor, ref); err != nil || d.Replaced != nil || d.Revision != 4 || !reflect.DeepEqual(d.Draft, checked.Draft) {
		t.Fatal("take back", err)
	}
}

func TestGraphRestoreConcurrentPublication(t *testing.T) {
	h := automationLab(t)
	s, ctx := h.svc, h.operatorCtx
	ref, _ := h.draft(t, "MANUAL")
	v, err := s.Version(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	next := api.SaveGraph{ID: ref.ID, Revision: 1, Name: "Current", Draft: graphExample()}
	next.Draft.Nodes[0].X = 52
	if _, err := s.Save(ctx, next); err != nil {
		t.Fatal(err)
	}
	next.Revision = 2
	view, err := s.Preview(ctx, next)
	if err != nil || view.Plan == nil {
		t.Fatal("prepare", err)
	}
	in := api.RestoreGraph{GraphRef: ref, Revision: 2, Latest: 1, Digest: v.Release.Digest}
	if _, err := s.Publish(ctx, api.PublishGraph{ID: ref.ID, Revision: 2, Digest: view.Plan.Digest}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Restore(ctx, in); !errors.Is(err, access.ErrConflict) {
		t.Fatal("publication was not detected", err)
	}
	in.Latest = 2
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for range 2 {
		wg.Go(func() { _, err := s.Restore(ctx, in); results <- err })
	}
	wg.Wait()
	a, b := <-results, <-results
	if a != nil && b != nil || a == nil && b == nil || !errors.Is(errors.Join(a, b), access.ErrConflict) {
		t.Fatal("two restores", a, b)
	}
	d, err := s.Detail(ctx, ref)
	if err != nil || d.Latest != 2 || d.Revision != 3 || len(d.Versions) != 2 || !reflect.DeepEqual(d.Draft, v.Plan.Draft) || d.Versions[0].Digest != view.Plan.Digest {
		t.Fatal("unexpected restored draft or publication", err)
	}
}

func TestGraphRestoreRechecksProjectAndPinnedInputs(t *testing.T) {
	h := newProjectLab(t, engine.Bundle)
	g := graphService(t, h.roleLab)
	g.CheckProject = h.service.CheckGraphProject
	g.ResolveSetting = h.service.ResolveSetting
	h.service.SettingUsers = g.SettingUsers
	project := h.workspace(t, "项目授权")
	editor, grant := settingEditor(t, h, "projects.manage", "engine.create", "engine.read", "engine.edit", "engine.publish")
	pin := publishSetting(t, h, editor, api.SettingChange{SettingScope: api.SettingScope{ProjectID: project.ProjectID, Environment: project.Environment}, Name: "period", Kind: "number", Value: "5", Change: "测试间隔"})
	env := []api.GraphEnvironmentSource{{Kind: "set", SetID: "local", Revision: 7}}
	allowed := true
	g.CheckEnvironmentSources = func(_ context.Context, _ *sql.Tx, _ access.Subject, p string, sources []api.GraphEnvironmentSource) error {
		if p != project.ProjectID || !allowed || !reflect.DeepEqual(sources, env) {
			return access.ErrDenied
		}
		return nil
	}
	source := graphExample()
	source.Nodes[0].Environment = env
	source.Nodes[0].Parameters[0].Setting = &pin.SettingRef
	base, err := g.Save(editor, api.SaveGraph{Name: "项目", ProjectID: project.ProjectID, Draft: source})
	if err != nil {
		t.Fatal(err)
	}
	check, err := g.Preview(editor, api.SaveGraph{ID: base.ID, Name: base.Name, Draft: source, Revision: 1})
	if err != nil || check.Plan == nil {
		t.Fatal("source", err, check.Issues)
	}
	if _, err := g.Publish(editor, api.PublishGraph{ID: base.ID, Revision: 1, Digest: check.Plan.Digest}); err != nil {
		t.Fatal(err)
	}
	if _, err := g.Save(editor, api.SaveGraph{ID: base.ID, Name: base.Name, Revision: 1, Draft: graphExample()}); err != nil {
		t.Fatal(err)
	}
	in := api.RestoreGraph{GraphRef: api.GraphRef{ID: base.ID, Version: 1}, Revision: 2, Latest: 1, Digest: check.Plan.Digest, ProjectID: project.ProjectID}
	_, hidden, _ := h.operator(t, "no-project", "engine.read", "engine.edit")
	_, denied, _ := h.operator(t, "no-setting", "engine.read", "engine.edit", "projects.read")
	if d, err := g.Detail(hidden, in.GraphRef); err != nil || d.CanRestore || d.ProjectID != "" {
		t.Fatal("hidden project", err)
	}
	for _, actor := range []context.Context{hidden, denied} {
		if _, err := g.Restore(actor, in); !errors.Is(err, access.ErrDenied) {
			t.Fatal("private dependency", err)
		}
	}
	missing := in
	missing.ProjectID = ""
	if _, err := g.Restore(editor, missing); !errors.Is(err, access.ErrDenied) {
		t.Fatal("unassigned", err)
	}
	allowed = false
	if _, err := g.Restore(editor, in); !errors.Is(err, access.ErrDenied) {
		t.Fatal("environment grant", err)
	}
	if d, err := g.Detail(editor, in.GraphRef); err != nil || d.Revision != 2 || d.Replaced != nil {
		t.Fatal("failed attempt changed draft", err)
	}
	allowed = true
	if out, err := g.Restore(editor, in); err != nil || out.ProjectID != project.ProjectID {
		t.Fatal("authorized restore", err)
	}
	if d, err := g.Detail(editor, in.GraphRef); err != nil || !reflect.DeepEqual(d.Draft, check.Plan.Draft) {
		t.Fatal("fixed inputs changed", err)
	}
	if err := h.s.Withdraw(h.admin, withdraw(grant)); err != nil {
		t.Fatal(err)
	}
	if _, err := g.Restore(editor, in); !errors.Is(err, access.ErrDenied) {
		t.Fatal("withdrawn editor", err)
	}
}

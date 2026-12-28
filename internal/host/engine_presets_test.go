package host

import (
	"errors"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestGraphPresetLibrary(t *testing.T) {
	h := newProjectLab(t, engine.Bundle)
	s := graphService(t, h.roleLab)
	s.CheckProject = h.service.CheckGraphProject
	project := h.workspace(t, "store").ProjectID
	other := h.workspace(t, "other").ProjectID
	_, ctx, _ := h.operator(t, "author", "projects.read", "projects.manage", "engine.create", "engine.read", "engine.edit", "engine.publish", "engine.rules", "engine.run")
	_, reader, grant := h.operator(t, "reader", "projects.read", "engine.read")
	_, hidden, _ := h.operator(t, "hidden", "projects.read")
	wait := func(seconds string) api.GraphDraft {
		d := graphSequence(api.GraphNode{ID: "wait", Version: 1, Type: "engine.wait", Inputs: []api.GraphInput{{Name: "seconds", Value: &seconds}}})
		d.Nodes[0].Sources = []string{"MANUAL", "UPSTREAM"}
		return d
	}
	save := func(name, scope string, d api.GraphDraft, publish bool) api.GraphTemplatePoint {
		t.Helper()
		g, err := s.Save(ctx, api.SaveGraph{ProjectID: scope, Name: name, Draft: d})
		if err != nil {
			t.Fatal("save", err)
		}
		ref := api.GraphTemplatePoint{ID: g.ID, Revision: g.Revision, ProjectID: scope}
		if !publish {
			return ref
		}
		x, err := s.Preview(ctx, api.SaveGraph{ID: g.ID, Revision: g.Revision, Name: name, Draft: d})
		if err != nil || x.Plan == nil {
			t.Fatal(x, err)
		}
		v, err := s.Publish(ctx, api.PublishGraph{ID: g.ID, Revision: g.Revision, Digest: x.Plan.Digest})
		if err != nil {
			t.Fatal(err)
		}
		ref.Latest = v.Version
		return ref
	}
	parent := save("构建", project, wait("1"), true)
	source := save("分发", project, wait("2"), true)
	rule, err := s.RuleApply(ctx, api.RuleApply{Change: api.RuleChange{Action: "publish", Spec: api.RuleSpec{
		GraphID: source.ID, Version: 1, Entry: "entry", Source: "UPSTREAM", Inputs: []api.GraphValue{}, Upstream: api.GraphRef{ID: parent.ID, Version: 1},
	}}})
	if err != nil || rule.Enabled {
		t.Fatal("source rule", rule, err)
	}
	create := api.SaveFlowPreset{FlowPresetRef: api.FlowPresetRef{ProjectID: project}, Name: "门店发布", Description: "停用的上游依赖", Source: &source, Entries: []string{"entry"}, Rules: []api.RuleRef{rule.RuleRef}}
	credential := wait("1")
	credential.Nodes[0].Parameters = []api.GraphPort{{Name: "credential", Kind: "credential", Required: true}}
	private := save("凭据", project, credential, false)
	badCopy := create
	badCopy.Source, badCopy.Rules = &private, nil
	if _, err := s.SaveFlowPreset(ctx, badCopy); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("credential", err)
	}
	if _, err := s.SaveFlowPreset(reader, create); !errors.Is(err, access.ErrDenied) {
		t.Fatal("unauthorized create", err)
	}
	v, err := s.SaveFlowPreset(ctx, create)
	if err != nil || !v.Writable || v.Revision != 1 || v.Dependencies != 1 {
		t.Fatal("source preset", v, err)
	}
	if _, err := s.SaveFlowPreset(ctx, create); !errors.Is(err, access.ErrConflict) {
		t.Fatal("duplicate", err)
	}
	selection, err := s.FlowPreset(ctx, v.FlowPresetRef)
	if err != nil || len(selection.Draft.Nodes) != 3 || len(selection.Draft.Nodes[0].Sources) != 0 || selection.Draft.Nodes[0].Sources == nil ||
		len(selection.Rules) != 1 || selection.Rules[0].GraphID != "" || selection.Rules[0].Upstream.ID != parent.ID {
		t.Fatal(selection, err)
	}
	if x, err := s.FlowPreset(reader, v.FlowPresetRef); err != nil || len(x.Rules) != 0 || x.Writable {
		t.Fatal("hidden rules", x, err)
	}
	if x, err := s.FlowPreset(hidden, v.FlowPresetRef); !errors.Is(err, access.ErrDenied) || x.Name != "" {
		t.Fatal("hidden", x, err)
	}
	if _, err := s.RemoveFlowPreset(reader, v.FlowPresetRef); !errors.Is(err, access.ErrDenied) {
		t.Fatal("unauthorized delete", err)
	}
	if _, err := s.Save(ctx, api.SaveGraph{ID: source.ID, Revision: 1, Name: "新版", Draft: wait("5")}); err != nil {
		t.Fatal(err)
	}
	create.FlowPresetRef = v.FlowPresetRef
	if _, err := s.SaveFlowPreset(ctx, create); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale overwrite", err)
	}
	if x, err := s.FlowPreset(ctx, v.FlowPresetRef); err != nil || *x.Draft.Nodes[1].Inputs[0].Value != "2" {
		t.Fatal("snapshot", x, err)
	}
	sourcePoint := api.GraphTemplatePoint{ProjectID: project, ID: v.ID, Revision: 1, Preset: true}
	q := api.GraphTemplateQuery{Source: sourcePoint, Target: save("外部", other, wait("1"), false)}
	if found, err := s.TemplateEntries(ctx, q); err != nil || len(found) != 1 || len(found[0].Issues) != 0 {
		t.Fatal("cross project", found, err)
	}
	point := save("变更路径", project, wait("3"), true)
	options := api.FlowPresetRules{Preset: v.FlowPresetRef, Target: api.GraphRef{ID: point.ID, Version: 1}}
	if found, err := s.FlowPresetRules(ctx, options); err != nil || len(found) != 0 {
		t.Fatal("different path", found, err)
	}
	copied := wait("2")
	copied.Nodes[0].ID = "appended"
	copied.Edges[0].From = "appended"
	point = save("采用副本", project, copied, true)
	options.Target.ID = point.ID
	proposals, err := s.FlowPresetRules(ctx, options)
	if err != nil || len(proposals) != 1 || proposals[0].Entry != "appended" {
		t.Fatal("rule choices", proposals, err)
	}
	publish := api.RuleApply{Preset: &v.FlowPresetRef, Change: api.RuleChange{Action: "publish", Spec: proposals[0]}}
	bad := publish
	bad.Change.Spec.Event = "failed"
	if _, err := s.RuleApply(ctx, bad); !errors.Is(err, access.ErrConflict) {
		t.Fatal("tampered", err)
	}
	disabled, err := s.RuleApply(ctx, publish)
	if err != nil || disabled.Enabled {
		t.Fatal("disabled", disabled, err)
	}
	if _, err := s.RuleApply(ctx, publish); !errors.Is(err, access.ErrConflict) {
		t.Fatal("duplicate rule", err)
	}
	if err := h.s.Withdraw(h.admin, withdraw(grant)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FlowPreset(reader, v.FlowPresetRef); !errors.Is(err, access.ErrDenied) {
		t.Fatal("revoked", err)
	}
	renamed, err := s.SaveFlowPreset(ctx, api.SaveFlowPreset{FlowPresetRef: v.FlowPresetRef, Name: "归档副本"})
	if err != nil || renamed.Revision != 2 {
		t.Fatal("rename", renamed, err)
	}
	if _, err := s.RemoveFlowPreset(ctx, v.FlowPresetRef); !errors.Is(err, access.ErrConflict) {
		t.Fatal("old revision", err)
	}
	if _, err := s.RemoveFlowPreset(ctx, renamed.FlowPresetRef); err != nil {
		t.Fatal("remove", err)
	}
	if entries, err := s.FlowPresets(ctx, api.ProjectRef{ID: project}); err != nil || len(entries) != 0 {
		t.Fatal(entries, err)
	}
	if r, err := s.Rules(ctx, options.Target); err != nil || len(r.Rules) != 1 || r.Rules[0].Enabled {
		t.Fatal("adopted rule changed", err)
	}
}

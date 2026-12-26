//go:build iot || rooms || flows || complete

package host

import (
	"errors"
	"slices"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/catalog"
	"github.com/Yui100901/matrestra/internal/modules/clients"
	"github.com/Yui100901/matrestra/internal/modules/projects"
	"github.com/Yui100901/matrestra/internal/modules/scenes"
	scene "github.com/Yui100901/matrestra/internal/modules/scenes/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

type roomLab struct {
	*projectLab
	ops  *scene.Service
	area api.ProjectChange
}

func roomFixture(t *testing.T, extras []module.Bundle, rights ...string) *roomLab {
	t.Helper()
	modules := append([]module.Bundle{catalog.Bundle, projects.Bundle}, extras...)
	modules = append(modules, scenes.Bundle)
	if slices.Contains(rights, "clients.read") {
		modules = append(modules, clients.Bundle)
	}
	h := featureFixture(t, modules...)
	points := []string{"projects.read", "projects.manage", "projects.create", "projects.link", "projects.inspect", "projects.control", "projects.subscribe", "projects.automate", "catalog.read", "scenes.read", "scenes.define", "scenes.bind", "scenes.publish", "scenes.run", "scenes.automate"}
	_, ctx, b := h.operator(t, "designer", append(points, rights...)...)
	p := &projectLab{roleLab: h, ctx: ctx, binding: b, service: projectService(h.runtime())}
	return &roomLab{projectLab: p, ops: sceneService(h.runtime(), startup{}), area: p.workspace(t, "会议中心")}
}
func (h *roomLab) inspect(t *testing.T, c api.SceneChange) (api.SceneImpact, api.SceneApply) {
	t.Helper()
	impact, err := h.ops.Preview(h.ctx, c)
	if err != nil {
		t.Fatal("scene preview", c.Action, err)
	}
	var identity api.Proof
	high := c.Action == "publish" && (c.Operation.Source == "APP" || c.Operation.Source == "RESOURCE_EVENT")
	if impact.Verification != high || high && !impact.Confirmation {
		t.Fatal("unexpected verification", c.Action, impact)
	}
	if high {
		if _, err := h.ops.Review(h.ctx, api.SceneReview{Change: c}); err == nil {
			t.Fatal("unverified external publication")
		}
		identity = operatorProof()
	}
	if impact.Confirmation {
		if _, err := h.ops.Apply(h.ctx, api.SceneApply{Change: c}); err == nil {
			t.Fatal("missing consent", c.Action)
		}
	}
	proof, err := h.ops.Review(h.ctx, api.SceneReview{Change: c, Proof: identity})
	if err != nil {
		t.Fatal("scene review", c.Action, err)
	}
	return impact, api.SceneApply{Change: c, Token: proof.Token}
}
func (h *roomLab) change(t *testing.T, c api.SceneChange) api.SceneChange {
	t.Helper()
	_, in := h.inspect(t, c)
	out, err := h.ops.Apply(h.ctx, in)
	if err != nil || out.Action != c.Action {
		t.Fatal("scene apply", c.Action, err)
	}
	if _, err := h.ops.Apply(h.ctx, in); err == nil {
		t.Fatal("duplicate scene change")
	}
	return out
}
func (h *roomLab) layout(t *testing.T, roles []api.SceneRole, in, out []api.FieldSpec) api.SceneTemplate {
	t.Helper()
	v := api.SceneTemplate{Name: "共享场景", ProjectID: h.area.ProjectID, Roles: roles, Inputs: in, Outputs: out}
	return *h.change(t, api.SceneChange{Action: "template", Template: &v}).Template
}
func (h *roomLab) room(t *testing.T, template api.SceneTemplate, name string, links ...api.SceneBinding) api.SceneInstance {
	t.Helper()
	v := api.SceneInstance{ProjectID: h.area.ProjectID, Environment: h.area.Environment, TemplateID: template.ID, TemplateVersion: template.Version, Name: name, Bindings: links}
	return *h.change(t, api.SceneChange{Action: "bind", Instance: &v}).Instance
}
func (h *roomLab) publish(t *testing.T, o api.SceneOperation) api.SceneOperation {
	t.Helper()
	return *h.change(t, api.SceneChange{Action: "publish", Operation: &o}).Operation
}
func roomOperation(v api.SceneInstance, key string) api.SceneOperation {
	return api.SceneOperation{Ref: api.OperationRef{InstanceID: v.ID, Key: key, Version: 1}, Name: key, Source: "API", BindingRevision: v.Revision, TimeoutSeconds: 60, Concurrency: 1, MaxExpanded: 16}
}

func TestSceneDirectDefinitionsAreIsolatedAndRetrySafe(t *testing.T) {
	h := roomFixture(t, nil)
	const key = "e34471e9-1a96-457a-b80b-af7123331c7e"
	template := api.SceneTemplate{Name: "会议室", ProjectID: h.area.ProjectID}
	save := api.SceneApply{Change: api.SceneChange{Action: "template", Template: &template}, RequestID: key}
	_, reader, _ := h.operator(t, "reader", "projects.read", "scenes.read")
	if _, err := h.ops.Apply(reader, save); !errors.Is(err, access.ErrDenied) {
		t.Fatal("reader created definition", err)
	}
	once := func(req api.SceneApply) api.SceneChange {
		t.Helper()
		type result struct {
			c   api.SceneChange
			err error
		}
		done := make(chan result, 2)
		for range 2 {
			go func() { c, err := h.ops.Apply(h.ctx, req); done <- result{c, err} }()
		}
		a, b := <-done, <-done
		if a.err != nil {
			a, b = b, a
		}
		if a.err != nil || !errors.Is(b.err, access.ErrConflict) || b.c.Action != "" {
			t.Fatal("retry", req.Change.Action, a.err, b.err)
		}
		return a.c
	}
	v := once(save).Template
	if v.ID == "" || v.Version != 1 {
		t.Fatal("first template")
	}
	room := api.SceneInstance{Name: "甲", TemplateID: v.ID, TemplateVersion: 1, Environment: h.area.Environment, ProjectID: h.area.ProjectID}
	bind := api.SceneApply{Change: api.SceneChange{Action: "bind", Instance: &room}, RequestID: key}
	bound := once(bind).Instance
	room.Name = "重复覆盖"
	if _, err := h.ops.Apply(h.ctx, bind); !errors.Is(err, access.ErrConflict) {
		t.Fatal("overwrote first binding", err)
	}
	edit := api.SceneApply{Change: api.SceneChange{Action: "template", Template: v}}
	if next := once(edit).Template; next.Version != 2 || next.ID != v.ID {
		t.Fatal("wrong template version")
	}
	cat, err := h.ops.Catalog(h.ctx, api.ProjectRef{ID: h.area.ProjectID})
	if err != nil || len(cat.Templates) != 2 || len(cat.Operations) != 0 || len(cat.Instances) != 1 || cat.Instances[0].Name != "甲" || cat.Instances[0].TemplateVersion != 1 {
		t.Fatal("template moved live targets", err)
	}
	acct, err := h.s.Me(h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	for action, id := range map[string]string{"bind": bound.ID, "template": v.ID} {
		var count int
		err = h.db.Read().QueryRowContext(t.Context(), "SELECT count(*) FROM audit_records WHERE space_id=? AND subject=? AND action=? AND target=? AND outcome='ok'", acct.Space.ID, h.binding.MemberID, "scenes."+action, id).Scan(&count)
		if err != nil || action == "template" && count != 2 || action == "bind" && count != 1 {
			t.Fatal("audit", action, count, err)
		}
	}
	bound.Name = "乙"
	rename := api.SceneApply{Change: api.SceneChange{Action: "bind", Instance: bound}}
	next := once(rename).Instance
	if next.Revision != 2 || next.Name != "乙" {
		t.Fatal("unpublished rename")
	}
	retire := api.SceneChange{Action: "retire", Instance: next}
	_, stop := h.inspect(t, retire)
	if err := h.s.Withdraw(h.admin, withdraw(h.binding)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.ops.Apply(h.ctx, save); !errors.Is(err, access.ErrDenied) {
		t.Fatal("definition after revocation", err)
	}
	if _, err := h.ops.Apply(h.ctx, stop); !errors.Is(err, access.ErrDenied) {
		t.Fatal("retirement after revocation", err)
	}
}

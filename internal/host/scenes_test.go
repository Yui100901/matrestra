//go:build iot || rooms || flows || complete

package host

import (
	"slices"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/catalog"
	"github.com/Yui100901/matrestra/internal/modules/clients"
	"github.com/Yui100901/matrestra/internal/modules/projects"
	"github.com/Yui100901/matrestra/internal/modules/scenes"
	scene "github.com/Yui100901/matrestra/internal/modules/scenes/app"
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
	proof, err := h.ops.Review(h.ctx, api.SceneReview{Change: c, Proof: operatorProof()})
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

//go:build iot || rooms || complete

package host

import (
	"errors"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/actions"
	"github.com/Yui100901/matrestra/internal/modules/batches"
	"github.com/Yui100901/matrestra/internal/modules/https"
	"github.com/Yui100901/matrestra/internal/modules/identity"
	"github.com/Yui100901/matrestra/internal/modules/nodes"
	"github.com/Yui100901/matrestra/internal/modules/telemetry"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

func roomDevices(t *testing.T, extras []module.Bundle, points ...string) *roomLab {
	t.Helper()
	modules := []module.Bundle{nodes.Bundle, identity.Bundle, https.Bundle, telemetry.Bundle, actions.Bundle, batches.Bundle}
	rights := []string{"nodes.types", "nodes.define", "nodes.read", "nodes.create", "nodes.manage", "identity.read", "identity.enroll", "actions.read", "actions.run", "batches.read", "batches.run"}
	return roomFixture(t, append(modules, extras...), append(rights, points...)...)
}
func (h *roomLab) deviceType(t *testing.T, d api.NodeType) api.NodeType {
	t.Helper()
	def, err := nodeService(h.roleLab).Publish(h.ctx, api.PublishNodeType{Definition: d})
	if err != nil {
		t.Fatal("type", err)
	}
	return def
}
func (h *roomLab) link(t *testing.T, n api.Node, role api.SceneRole) api.SceneBinding {
	t.Helper()
	c := h.area
	c.Target, c.TargetRevision, c.Fields, c.Entry = n.ID, n.Revision, role.Fields, "scene"
	p := h.changeProject(t, c)
	h.area.Revision = p.Revision
	info, err := h.service.Detail(h.ctx, api.ProjectRef{ID: p.ID})
	if err != nil {
		t.Fatal("links", err)
	}
	for _, r := range info.References {
		if r.Resource.ID == n.ID {
			return api.SceneBinding{Role: role.Key, Reference: r.ID, Target: n.ID, TargetRevision: n.Revision, Entry: r.Entry}
		}
	}
	t.Fatal("no reference")
	return api.SceneBinding{}
}
func (h *roomLab) lamp(t *testing.T) (api.NodeType, api.SceneTemplate) {
	t.Helper()
	def := h.deviceType(t, sensorDefinition())
	role := api.SceneRole{Key: "lamp", TypeID: def.ID, Capability: def.Version, Count: 1, Fields: []string{"action.dim", "property.brightness"}}
	return def, h.layout(t, []api.SceneRole{role}, def.Schema.Actions[1].Inputs, nil)
}
func dimOperation(layout api.SceneTemplate, i api.SceneInstance) api.SceneOperation {
	o := roomOperation(i, "dim")
	o.Entry, o.Kind, o.Inputs = "dim", "action", layout.Inputs
	o.Effects = []api.SceneEffect{{Role: "lamp", Action: "dim", Inputs: []api.SceneArgument{{Key: "brightness", From: "brightness"}}}}
	return o
}
func TestSceneBindingsPinRolesAndRecheckChanges(t *testing.T) {
	h := roomDevices(t, nil)
	def, layout := h.lamp(t)
	role := layout.Roles[0]
	lamp := func(name string) api.SceneBinding {
		return h.link(t, addNode(t, nodeService(h.roleLab), h.ctx, def, name), role)
	}
	a := h.room(t, layout, "甲", lamp("甲灯"))
	b := h.room(t, layout, "乙", lamp("乙灯"))
	first := h.publish(t, dimOperation(layout, a))
	second := h.publish(t, dimOperation(layout, b))
	for _, edit := range []func(*api.SceneInstance){
		func(v *api.SceneInstance) { v.Bindings = nil },
		func(v *api.SceneInstance) { v.Bindings[0].Role = "fan" },
		func(v *api.SceneInstance) { v.Bindings[0].Target = b.Bindings[0].Target },
		func(v *api.SceneInstance) { v.Bindings[0].TargetRevision++ },
		func(v *api.SceneInstance) { v.TemplateVersion++ },
	} {
		trial := a
		trial.Bindings = append([]api.SceneBinding{}, a.Bindings...)
		edit(&trial)
		if _, err := h.ops.Preview(h.ctx, api.SceneChange{Action: "bind", Instance: &trial}); err == nil {
			t.Fatal("invalid binding", trial)
		}
	}
	newer := first
	newer.Ref.Version++
	_, stale := h.inspect(t, api.SceneChange{Action: "publish", Operation: &newer})
	swap := a
	swap.Bindings = []api.SceneBinding{lamp("替换灯")}
	c := api.SceneChange{Action: "bind", Instance: &swap}
	impact, pending := h.inspect(t, c)
	if len(impact.Affected) != 1 || impact.Affected[0] != first.Ref || len(impact.Added) != 1 || len(impact.Removed) != 1 {
		t.Fatal(impact)
	}
	if result, err := h.ops.Apply(h.ctx, pending); err != nil || result.Instance.Revision != 2 {
		t.Fatal("replacement", result, err)
	}
	if _, err := h.ops.Apply(h.ctx, stale); err == nil {
		t.Fatal("old publication preview persisted")
	}
	second.Ref.Version++
	h.publish(t, second)
	unlink := api.ProjectChange{ProjectID: b.ProjectID, Revision: h.area.Revision, Action: "unlink", Reference: b.Bindings[0].Reference}
	in, err := h.service.Preview(h.ctx, unlink)
	if err != nil || !in.Blocked || in.HiddenReferences || len(in.Scenes) != 1 || in.Scenes[0] != b.ID {
		t.Fatal("usage", in, err)
	}
	if len(in.SceneDetails) != 1 || in.SceneDetails[0] != (api.ProjectSceneImpact{ID: b.ID, Name: b.Name, Environment: b.Environment}) {
		t.Fatal("missing blocked scene details", in)
	}
	_, restricted, _ := h.operator(t, "projectonly", "projects.read", "projects.link", "projects.manage")
	for _, change := range []api.ProjectChange{unlink, {Action: "delete", ProjectID: b.ProjectID, Revision: h.area.Revision}} {
		hidden, err := h.service.Preview(restricted, change)
		if err != nil || !hidden.Blocked || len(hidden.Scenes) != 0 || len(hidden.SceneDetails) != 0 || !hidden.HiddenReferences || len(hidden.References) != 0 || len(hidden.Removals) != 0 {
			t.Fatal("restricted preview exposed dependencies or lost the block", hidden, err)
		}
		if _, err := h.service.Review(restricted, api.ProjectReview{Change: change, Stamp: hidden.Stamp}); !errors.Is(err, access.ErrConflict) {
			t.Fatal("confirmation issued for blocked removal", err)
		}
		if _, err := h.service.Apply(restricted, api.ApplyProject{Change: change}); !errors.Is(err, access.ErrConflict) {
			t.Fatal("ignored hidden dependency", err)
		}
	}
	if _, err := h.service.Apply(h.ctx, api.ApplyProject{Change: unlink}); err == nil {
		t.Fatal("removed an active binding")
	}
	h.change(t, api.SceneChange{Action: "retire", Instance: &b})
	h.changeProject(t, unlink)
	if _, err := h.ops.Catalog(h.admin, api.ProjectRef{ID: b.ProjectID}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("no implicit admin", err)
	}
}

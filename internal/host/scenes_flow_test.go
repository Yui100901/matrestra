//go:build flows || rooms || complete

package host

import (
	"errors"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine"
	scenecontract "github.com/Yui100901/matrestra/internal/modules/scenes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

func pureFlow(t *testing.T, points ...string) (*roomLab, api.SceneOperation) {
	t.Helper()
	h := roomFixture(t, []module.Bundle{engine.Bundle}, append(points, "engine.create", "engine.read", "engine.edit", "engine.publish", "engine.run", "engine.rules")...)
	graphs := graphService(t, h.roleLab)
	h.ops.Graphs = graphs
	graphs.CheckPinned = h.ops.CheckPinned
	d := graphExample()
	d.Nodes[0].Sources = []string{"API", "APP", "FLOW_CALL"}
	g := publishGraph(t, graphs, h.ctx, d)
	in := []api.FieldSpec{{Key: "n", Type: "number", Required: true}}
	out := []api.FieldSpec{{Key: "positive", Type: "boolean", Required: true}}
	layout := h.layout(t, nil, in, out)
	space := h.room(t, layout, "纯流程")
	o := roomOperation(space, "test_sign")
	o.Kind, o.GraphID, o.GraphVersion, o.Entry, o.Inputs, o.Outputs = "flow", g.ID, g.Version, "start", in, out
	return h, o
}

func TestSceneFlowPreviewAfterRebinding(t *testing.T) {
	h, o := pureFlow(t)
	publish := api.SceneChange{Action: "publish", Operation: &o}
	_, ticket := h.inspect(t, publish)
	ref := api.ProjectRef{ID: h.area.ProjectID}
	cat, err := h.ops.Catalog(h.ctx, ref)
	if err != nil || len(cat.Instances) != 1 {
		t.Fatal("initial catalog", err)
	}
	room := cat.Instances[0]
	room.Name = "绑定已修订"
	bind := api.SceneChange{Action: "bind", Instance: &room}
	next := h.change(t, bind).Instance
	if _, err := h.ops.Preview(h.ctx, bind); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale binding", err)
	}
	if _, err := h.ops.Preview(h.ctx, publish); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale operation preview", err)
	}
	if _, err := h.ops.Review(h.ctx, api.SceneReview{Change: publish, Proof: operatorProof()}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale operation review", err)
	}
	if _, err := h.ops.Apply(h.ctx, ticket); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale operation apply", err)
	}
	_, viewer, _ := h.operator(t, "observer", "projects.read", "scenes.read")
	if _, err := h.ops.Preview(viewer, publish); !errors.Is(err, access.ErrDenied) {
		t.Fatal("stale operation without publish rights", err)
	}
	for _, rev := range []int64{0, -1, next.Revision + 1} {
		o.BindingRevision = rev
		if _, err := h.ops.Preview(h.ctx, publish); !errors.Is(err, access.ErrInvalid) {
			t.Fatal("invalid binding revision", rev, err)
		}
	}
	o.BindingRevision = next.Revision
	o.Entry = ""
	if _, err := h.ops.Preview(h.ctx, publish); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("missing flow entry", err)
	}
	o.Entry = "start"
	h.publish(t, o)
}

func TestSceneFlowPublicationAndIndependentRights(t *testing.T) {
	h, o := pureFlow(t)
	for _, edit := range []func(*api.SceneOperation){
		func(v *api.SceneOperation) { v.Source = "RESOURCE_EVENT" },
		func(v *api.SceneOperation) { v.Entry = "end" },
		func(v *api.SceneOperation) { v.GraphVersion++ },
		func(v *api.SceneOperation) { v.Inputs = nil },
		func(v *api.SceneOperation) { v.Outputs = []api.FieldSpec{{Key: "secret", Type: "boolean"}} },
		func(v *api.SceneOperation) { v.Children = []api.SceneChild{{End: "end", Operation: v.Ref}} },
	} {
		bad := o
		edit(&bad)
		if _, err := h.ops.Preview(h.ctx, api.SceneChange{Action: "publish", Operation: &bad}); err == nil {
			t.Fatal("invalid operation", bad)
		}
	}
	_, viewer, _ := h.operator(t, "observer", "projects.read", "scenes.read")
	if _, err := h.ops.Preview(viewer, api.SceneChange{Action: "publish", Operation: &o}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("view only", err)
	}
	h.publish(t, o)
	next := o
	next.Ref.Version++
	next.Name = "新版"
	h.publish(t, next)
	ref := api.ProjectRef{ID: h.area.ProjectID}
	catalog, err := h.ops.Catalog(viewer, ref)
	if err != nil || !catalog.Flows || len(catalog.Operations) != 2 || catalog.Operations[1].Ref != o.Ref {
		t.Fatal("catalog", err)
	}
	if catalog.CanBind || catalog.CanDefine || len(catalog.Access) != 1 || catalog.Access[0] != (api.SceneAccess{InstanceID: o.Ref.InstanceID}) {
		t.Fatal("reader", catalog.Access)
	}
	m, caller := h.account(t, "restricted-runner")
	h.bind(t, m, h.create(t, "read-project", "projects.read"), api.Scope{Project: "*", Environment: "*", Node: "*", Object: "*"})
	h.bind(t, m, h.create(t, "one-instance", "scenes.read", "scenes.run"), scenecontract.Scope(catalog.Instances[0]))
	h.bind(t, m, h.create(t, "different-object", "scenes.read", "scenes.publish", "scenes.automate", "scenes.define", "scenes.bind"), api.Scope{Project: "other", Environment: "*", Node: "*", Object: "*"})
	local, err := h.ops.Catalog(caller, ref)
	if err != nil || local.CanDefine || local.CanBind || len(local.Access) != 1 || local.Access[0] != (api.SceneAccess{InstanceID: o.Ref.InstanceID, Run: true}) {
		t.Fatal("scoped controls", err, local.Access)
	}
	h.change(t, api.SceneChange{Action: "disable", Ref: &o.Ref})
	c, err := h.ops.Catalog(h.ctx, ref)
	if err != nil || !c.CanDefine || !c.CanBind || len(c.Access) != 1 || !c.Access[0].Run || !c.Access[0].Disable || !c.Access[0].Publish {
		t.Fatal("owner", err, c.Access)
	}
	if err != nil || !c.Operations[1].Disabled || c.Operations[0].Disabled {
		t.Fatal("selective disable", err)
	}
}

func TestSceneProjectDeletionFollowsPublishedOperations(t *testing.T) {
	h, operation := pureFlow(t)
	del := api.ProjectChange{Action: "delete", ProjectID: h.area.ProjectID, Revision: h.area.Revision}
	before, approved := h.prepare(t, del)
	op := h.publish(t, operation)
	h.checkDeletionChanged(t, before, approved)
	live, approved := h.prepare(t, del)
	if len(live.Scenes) != 1 || live.Scenes[0] != op.Ref.InstanceID || live.Blocked {
		t.Fatal("operation must not duplicate or block the instance", live)
	}
	h.change(t, api.SceneChange{Action: "disable", Ref: &op.Ref})
	h.checkDeletionChanged(t, live, approved)
}

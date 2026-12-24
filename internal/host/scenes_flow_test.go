//go:build flows || rooms || complete

package host

import (
	"errors"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine"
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
	h.change(t, api.SceneChange{Action: "disable", Ref: &o.Ref})
	c, err := h.ops.Catalog(h.ctx, ref)
	if err != nil || !c.Operations[1].Disabled || c.Operations[0].Disabled {
		t.Fatal("selective disable", err)
	}
}

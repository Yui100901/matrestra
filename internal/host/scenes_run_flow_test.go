//go:build flows || rooms || complete

package host

import (
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	graphs "github.com/Yui100901/matrestra/internal/modules/engine/app"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func childCall(o api.SceneOperation) api.SceneChild {
	return api.SceneChild{Operation: o.Ref, End: "end", Inputs: []api.SceneArgument{{Key: "n", LiteralJSON: "-1"}}}
}

func TestSceneFlowWithoutDevices(t *testing.T) {
	h, parent := pureFlow(t)
	engine := h.ops.Graphs.(*graphs.Service)
	child := parent
	child.Ref.Key = "classify"
	child.Source, child.CallerProject = "FLOW_CALL", h.area.ProjectID
	h.publish(t, child)
	h.noCall(t, callScene(child, `{"n":0}`))
	parent.Children = []api.SceneChild{childCall(child)}
	h.publish(t, parent)
	in := callScene(parent, `{"n":2}`)
	v := h.run(t, in, "success")
	if len(v.Calls) != 2 || v.Calls[0].OutputsJSON != `{"positive":true}` || v.Calls[1].OutputsJSON != `{"positive":false}` || v.Calls[1].Parent != v.ID || v.Calls[1].Source != "FLOW_CALL" {
		t.Fatal(v)
	}
	for i, c := range v.Calls {
		detail, err := engine.Progress(h.ctx, api.RunRef{ID: c.RunID})
		if err != nil || detail.Run.Cause != v.ID || i == 1 && detail.Run.Parent != v.Calls[0].RunID || detail.Run.Status != "success" {
			t.Fatal("ancestry", detail.Run, err)
		}
	}
	if again := h.run(t, in, "success"); again.ID != v.ID {
		t.Fatal("retry")
	}
	in.InputsJSON = `{"n":5}`
	h.noCall(t, in)
	app := parent
	app.Source, app.Ref.Key = "APP", "external"
	h.publish(t, app)
	h.noCall(t, callScene(app, in.InputsJSON))
	h.change(t, api.SceneChange{Action: "disable", Ref: &child.Ref})
	h.noCall(t, callScene(parent, in.InputsJSON))
	h.result(t, v.ID, "success")
}

func TestSceneCycleExpansionAndExplicitCaller(t *testing.T) {
	h, base := pureFlow(t)
	parentProject := h.area
	foreign := h.workspace(t, "外部项目")
	h.area = foreign
	target := h.room(t, h.layout(t, nil, base.Inputs, base.Outputs), "下游")
	child := base
	child.Ref.InstanceID, child.Ref.Key = target.ID, "test_sign"
	child.Source, child.CallerProject = "FLOW_CALL", foreign.ProjectID
	h.publish(t, child)
	h.area = parentProject
	if _, err := h.ops.Preview(h.ctx, api.SceneChange{Action: "publish", Operation: withChild(base, child)}); err == nil {
		t.Fatal("implicit cross-project")
	}
	child.Ref.Version++
	child.CallerProject = parentProject.ProjectID
	h.publish(t, child)
	root := *withChild(base, child)
	h.publish(t, root)
	h.run(t, callScene(root, `{"n":4}`), "success")
	// root v2 -> foreign v3 -> leaf v1. Each immediate count is one.
	leaf := base
	leaf.Ref.Key = "leaf"
	leaf.Source, leaf.CallerProject = "FLOW_CALL", foreign.ProjectID
	h.publish(t, leaf)
	child.Ref.Version++
	child.Children = []api.SceneChild{childCall(leaf)}
	h.publish(t, child)
	root = *withChild(root, child)
	root.Ref.Version++
	root.MaxExpanded = 1
	h.publish(t, root)
	h.noCall(t, callScene(root, `{"n":4}`))
	// leaf v2 -> foreign v3 -> leaf v1. Reject a logical cycle even if
	// every individual reference points to an older immutable version.
	loop := *withChild(leaf, child)
	loop.Ref.Version++
	loop.Source, loop.CallerProject = "API", ""
	h.publish(t, loop)
	h.noCall(t, callScene(loop, `{"n":4}`))
	history, err := h.ops.History(h.ctx, api.SceneHistory{InstanceID: base.Ref.InstanceID})
	if err != nil || len(history.Items) != 1 {
		t.Fatal("rejected calls left side effects", err, len(history.Items))
	}
}

func withChild(p, c api.SceneOperation) *api.SceneOperation {
	p.Children = []api.SceneChild{childCall(c)}
	return &p
}

func (h *roomLab) waitOperation(t *testing.T, seconds string, sources ...string) api.GraphRef {
	t.Helper()
	d := graphSequence(api.GraphNode{ID: "delay", Type: "engine.wait", Version: 1, Inputs: []api.GraphInput{{Name: "seconds", Value: &seconds}}})
	d.Nodes[0].Sources = sources
	return publishGraph(t, h.ops.Graphs.(*graphs.Service), h.ctx, d)
}

func (h *roomLab) cycle(t *testing.T) {
	t.Helper()
	w := work.NewWorker(h.bus)
	h.ops.Graphs.(*graphs.Service).Register(w)
	w.OnError = func(err error) { t.Error(err) }
	w.Cycle(h.ctx)
	if err := h.db.Write(t.Context(), h.ops.Tick); err != nil {
		t.Fatal("advance", err)
	}
}

func TestSceneWaitRecheckAndConcurrency(t *testing.T) {
	h, o := pureFlow(t)
	g := h.waitOperation(t, "5", "API")
	o.GraphID, o.GraphVersion, o.Entry, o.Inputs, o.Outputs = g.ID, g.Version, "entry", nil, nil
	h.publish(t, o)
	in := callScene(o, "{}")
	v := h.run(t, in, "running")
	if v.Calls[0].RunID == "" {
		t.Fatal(v)
	}
	if h.run(t, in, "running").ID != v.ID {
		t.Fatal("waiting replay")
	}
	h.noCall(t, callScene(o, "{}"))
	h.now = h.now.Add(6 * time.Second)
	h.result(t, v.ID, "running")
	h.cycle(t)
	h.result(t, v.ID, "success")
	o.Ref.Version++
	o.TimeoutSeconds = 3
	h.publish(t, o)
	expired := h.run(t, callScene(o, "{}"), "running")
	h.now = h.now.Add(4 * time.Second)
	h.cycle(t)
	if out := h.result(t, expired.ID, "failed"); out.Reason != "timeout" {
		t.Fatal(out)
	}
	o.Ref.Version++
	o.TimeoutSeconds = 30
	h.publish(t, o)
	disabled := h.run(t, callScene(o, "{}"), "running")
	h.change(t, api.SceneChange{Action: "disable", Ref: &o.Ref})
	h.now = h.now.Add(7 * time.Second)
	h.cycle(t)
	if out := h.result(t, disabled.ID, "failed"); out.Reason != "revoked" {
		t.Fatal(out)
	}
}

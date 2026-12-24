//go:build rooms || complete

package host

import (
	"errors"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine"
	graphs "github.com/Yui100901/matrestra/internal/modules/engine/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

func combinedRoom(t *testing.T, extras []module.Bundle, points ...string) *roomLab {
	t.Helper()
	h := roomDevices(t, append(extras, engine.Bundle), append(points, "engine.create", "engine.read", "engine.edit", "engine.publish", "engine.run", "engine.rules")...)
	s := graphService(t, h.roleLab)
	h.ops.Graphs = s
	s.CheckPinned = h.ops.CheckPinned
	return h
}

func sceneFlow(instance string, g api.GraphRef, key string) api.SceneOperation {
	return api.SceneOperation{Ref: api.OperationRef{InstanceID: instance, Key: key, Version: 1}, BindingRevision: 1, Name: key, Source: "API", Kind: "flow", Entry: "entry", GraphID: g.ID, GraphVersion: g.Version, TimeoutSeconds: 90, Concurrency: 2, MaxExpanded: 16}
}

func TestSceneFlowActionTreeReservationAndWait(t *testing.T) {
	h := combinedRoom(t, nil)
	advance := h.wireClock()
	post := h.sender(t)
	child, client := h.single(t, post)
	child.Ref.Version++
	child.Source, child.CallerProject = "FLOW_CALL", h.area.ProjectID
	h.publish(t, child)
	g := h.waitOperation(t, "5", "API")
	parent := sceneFlow(child.Ref.InstanceID, g, "meeting")
	edge := api.SceneChild{Operation: child.Ref, End: "end", Inputs: []api.SceneArgument{{Key: "brightness", LiteralJSON: "75"}}}
	parent.Children = []api.SceneChild{edge, edge}
	h.publish(t, parent)
	h.noCall(t, callScene(parent, "{}")) // same physical target via two children
	parent.Children = parent.Children[:1]
	parent.Ref.Version++
	parent.MaxExpanded = 1
	h.publish(t, parent)
	h.noCall(t, callScene(parent, "{}")) // child + physical action > 1
	parent.Ref.Version++
	parent.MaxExpanded = 2
	h.publish(t, parent)
	v := h.run(t, callScene(parent, "{}"), "running")
	h.noCall(t, callScene(parent, "{}"))
	noCommand(t, client)
	detail, err := nodeService(h.roleLab).Detail(h.ctx, api.NodeRef{ID: v.Calls[1].Targets[0].NodeID})
	if err != nil {
		t.Fatal(err)
	}
	s := controls(t, h.roleLab)
	plan, err := s.Preview(h.ctx, dim(detail.Node))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Apply(h.ctx, api.ApplyAction{PreviewID: plan.ID}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("manual command during wait", err)
	}
	advance(6 * time.Second)
	h.result(t, v.ID, "running")
	noCommand(t, client)
	h.cycle(t)
	cmd, err := client.PullAction(t.Context())
	if err != nil || cmd == nil || cmd.OperationID != v.Calls[1].Targets[0].ID || cmd.Deadline > v.Calls[0].Deadline || cmd.Deadline > h.now.Add(time.Minute).UnixMilli() || string(cmd.Inputs) != `{"brightness":75}` {
		t.Fatal("child command", err, cmd)
	}
	if _, err := client.ReportResult(t.Context(), success(cmd)); err != nil {
		t.Fatal(err)
	}
	done := h.result(t, v.ID, "success")
	if len(done.Calls) != 2 || done.Calls[1].Parent != v.ID || done.Calls[1].State != "success" || done.Calls[0].RunID == "" {
		t.Fatal(done)
	}
	detailRun, err := h.ops.Graphs.(*graphs.Service).Progress(h.ctx, api.RunRef{ID: done.Calls[0].RunID})
	if err != nil || detailRun.Run.Cause != v.ID {
		t.Fatal(err)
	}
	late := h.run(t, callScene(parent, "{}"), "running")
	advance(6 * time.Second)
	h.cycle(t)
	h.change(t, api.SceneChange{Action: "disable", Ref: &parent.Ref})
	noCommand(t, client)
	if v := h.result(t, late.ID, "failed"); v.Calls[1].Targets[0].SentAt != 0 {
		t.Fatal("ancestor disabled", v)
	}
}

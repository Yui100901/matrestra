//go:build rooms || complete

package host

import (
	"context"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	graphs "github.com/Yui100901/matrestra/internal/modules/engine/app"
	"github.com/Yui100901/matrestra/internal/platform/work"
	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/sdk/terminal"
)

// Use a new key and a real enrollment. An old session being denied must not
// hide the coordinator resending to the same device after readmission.
func rejoinSceneDevice(t *testing.T, h *roomLab, node string) *terminal.Client {
	t.Helper()
	detail, err := nodeService(h.roleLab).Detail(h.ctx, api.NodeRef{ID: node})
	if err != nil {
		t.Fatal(err)
	}
	d := makeDeviceLab(t, h.roleLab, h.ctx, detail.Node)
	list, err := d.device.List(h.ctx)
	if err != nil || len(list) != 1 || list[0].State != "paused" {
		t.Fatal("expected paused device", err)
	}
	key, pub := keyPair(t)
	reg := applyDevice(t, d.device, h.ctx, invite(d.node, list[0].Revision, pub, false))
	c, err := terminal.New(terminal.Identity{KeyVersion: reg.Device.KeyVersion, Capability: d.node.Version}, key, h.sender(t), h.bus.Now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Enroll(t.Context(), device.Enrollment{Space: d.space, TypeID: d.node.TypeID, Code: reg.Code}); err != nil {
		t.Fatal(err)
	}
	if err := c.Connect(t.Context()); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestRecoverySnapshotSceneBeforeRelease(t *testing.T) {
	h := combinedRoom(t, nil)
	advance := h.wireClock()
	post, _, _, stop := startChannel(t, h.roleLab)
	h.ops.Actions = controls(t, h.roleLab)
	lamp, client := h.single(t, func(ctx context.Context, request []byte) (device.Response, error) {
		return post(ctx, request)
	})
	lamp.Ref.Version++
	lamp.Source, lamp.CallerProject = "FLOW_CALL", h.area.ProjectID
	h.publish(t, lamp)
	child := sceneFlow(lamp.Ref.InstanceID, h.waitOperation(t, "2", "FLOW_CALL"), "child")
	child.Source, child.CallerProject = "FLOW_CALL", h.area.ProjectID
	child.Children = []api.SceneChild{{Operation: lamp.Ref, End: "end", Inputs: []api.SceneArgument{{Key: "brightness", LiteralJSON: "75"}}}}
	h.publish(t, child)
	parent := sceneFlow(lamp.Ref.InstanceID, h.waitOperation(t, "2", "API"), "parent")
	parent.Children = []api.SceneChild{{Operation: child.Ref, End: "end"}}
	h.publish(t, parent)
	in := callScene(parent, "{}")
	run := h.run(t, in, "running")
	advance(3 * time.Second)
	h.cycle(t)
	advance(3 * time.Second)
	// Complete the child graph, leaving the scene coordinator one tick behind.
	engine := h.ops.Graphs.(*graphs.Service)
	worker := work.NewWorker(h.bus)
	engine.Register(worker)
	worker.OnError = func(err error) { t.Error(err) }
	worker.Cycle(h.ctx)
	held := h.result(t, run.ID, "running")
	if len(held.Calls) != 3 || held.Calls[0].State != "ready" || held.Calls[1].State != "computing" || held.Calls[2].State != "pending" {
		t.Fatal("unexpected pre-release state", held.Calls)
	}
	detail, err := engine.Progress(h.ctx, api.RunRef{ID: held.Calls[1].RunID})
	if err != nil || detail.Run.Status != "success" {
		t.Fatal("expected committed graph result", detail.Run.Status, err)
	}
	target := held.Calls[2].Targets[0]
	noCommand(t, client)
	restore := recoverySnapshot(t, h.lab)

	// An ordinary restart of the same database should release exactly once.
	stop()
	h.reopen()
	attachSceneRecovery(t, h, h.lab)
	post, _, _, stop = startChannel(t, h.roleLab)
	if err := h.db.Write(t.Context(), h.ops.Tick); err != nil {
		t.Fatal(err)
	}
	cmd, err := client.PullAction(t.Context())
	if err != nil || cmd == nil || cmd.OperationID != target.ID {
		t.Fatal("ordinary restart did not release reserved command", err)
	}
	if _, err := client.ReportResult(t.Context(), success(cmd)); err != nil {
		t.Fatal(err)
	}
	h.result(t, run.ID, "success")
	noCommand(t, client)
	stop()

	r := restore()
	resumeRecovered(t, r)
	attachSceneRecovery(t, h, r)
	fresh := rejoinSceneDevice(t, h, target.NodeID)
	for range 2 {
		h.now = h.now.Add(2 * time.Second)
		if err := h.db.Write(t.Context(), h.ops.Tick); err != nil {
			t.Fatal(err)
		}
		if cmd, err := fresh.PullAction(t.Context()); err != nil {
			t.Fatal(err)
		} else if cmd != nil {
			t.Fatalf("historical scene resent reserved target after re-enrollment, same operation=%t", cmd.OperationID == target.ID)
		}
	}
	got := h.run(t, in, "unknown")
	if got.ID != run.ID || got.Reason != "restored" || got.FinishedAt == 0 || len(got.Calls) != len(held.Calls) {
		t.Fatal("missing historical uncertainty")
	}
	for i, call := range got.Calls {
		if call.State != "unknown" || call.Reason != "restored" || call.ID != held.Calls[i].ID || call.RunID != held.Calls[i].RunID {
			t.Fatal("lost scene history", i)
		}
	}
	if a := got.Calls[2].Targets[0]; a.ID != target.ID || a.State != "unknown" || a.Reason != "restored" || a.SentAt != 0 {
		t.Fatal("incorrect target evidence", a)
	}
	h.result(t, run.ID, "unknown")
	history, err := h.ops.History(h.ctx, api.SceneHistory{InstanceID: parent.Ref.InstanceID})
	if err != nil || len(history.Items) != 1 || history.Items[0].ID != run.ID || history.Items[0].State != "unknown" {
		t.Fatal("unexpected history after retry", err)
	}
	var records, slots, locks int
	err = r.db.Read().QueryRowContext(t.Context(), `SELECT
 (SELECT count(*) FROM audit_records WHERE cause=? AND target=? AND action='scenes.unknown' AND outcome='unknown'),
 (SELECT count(*) FROM scene_slots WHERE invocation=?),
 (SELECT count(*) FROM scene_locks WHERE invocation=?)`, run.ID, run.ID, run.ID, run.ID).Scan(&records, &slots, &locks)
	if err != nil || records != 1 || slots != 0 || locks != 0 {
		t.Fatal("recovery audit or stale reservations", records, slots, locks, err)
	}
	noCommand(t, fresh)
}

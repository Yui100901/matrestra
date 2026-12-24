//go:build iot || rooms || complete

package host

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/sdk/terminal"
)

func (h *roomLab) enroll(t *testing.T, send terminal.Transport, n api.Node) *terminal.Client {
	t.Helper()
	x := makeDeviceLab(t, h.roleLab, h.ctx, n).issue(t, false)
	c, err := terminal.New(terminal.Identity{KeyVersion: 1, Capability: n.Version}, x.key, send, func() time.Time { return h.bus.Now() })
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.Enroll(t.Context(), device.Enrollment{Space: x.h.space, TypeID: n.TypeID, Code: x.invite.Code}); err != nil {
		t.Fatal(err)
	}
	if err := c.Connect(t.Context()); err != nil {
		t.Fatal(err)
	}
	return c
}

func (h *roomLab) sender(t *testing.T) terminal.Transport {
	t.Helper()
	post, _, _, _ := startChannel(t, h.roleLab)
	h.ops.Actions = controls(t, h.roleLab)
	return post
}

func (h *roomLab) single(t *testing.T, post terminal.Transport) (api.SceneOperation, *terminal.Client) {
	t.Helper()
	def, layout := h.lamp(t)
	n := addNode(t, nodeService(h.roleLab), h.ctx, def, "一号灯")
	room := h.room(t, layout, "会议室", h.link(t, n, layout.Roles[0]))
	c := h.enroll(t, post, n)
	return h.publish(t, dimOperation(layout, room)), c
}

func noCommand(t *testing.T, c *terminal.Client) {
	t.Helper()
	if v, err := c.PullAction(t.Context()); err != nil || v != nil {
		t.Fatal("unexpected command", v, err)
	}
}

func TestSceneActionWithoutEngine(t *testing.T) {
	h := roomDevices(t, nil)
	advance := h.wireClock()
	op, c := h.single(t, h.sender(t))
	for _, values := range []string{`{"brightness":1,"node":"another"}`, `{"brightness":101}`, `{"brightness":2,"brightness":3}`, `{"brightness":1.5}`, `{}`} {
		h.noCall(t, callScene(op, values))
	}
	in := callScene(op, `{"brightness":60}`)
	bad := in
	bad.BindingRevision++
	h.noCall(t, bad)
	bad = in
	bad.Key = ""
	h.noCall(t, bad)
	_, viewer, _ := h.operator(t, "scene-reader", "projects.read", "scenes.read")
	if _, err := h.ops.Invoke(viewer, in); !errors.Is(err, access.ErrDenied) {
		t.Fatal("read only", err)
	}
	noCommand(t, c)
	v := h.run(t, in, "running")
	target := v.Calls[0].Targets[0]
	if target.State != "queued" || target.Role != "lamp" || target.Name != "一号灯" || target.Action != "dim" || v.Source != "API" {
		t.Fatal("intent", target)
	}
	if h.run(t, in, "running").ID != v.ID {
		t.Fatal("duplicate")
	}
	bad = in
	bad.InputsJSON = `{"brightness":10}`
	h.noCall(t, bad)
	h.noCall(t, callScene(op, in.InputsJSON))
	cmd, err := c.PullAction(t.Context())
	if err != nil || cmd == nil || cmd.OperationID != target.ID || string(cmd.Inputs) != in.InputsJSON || cmd.Target != target.NodeID {
		t.Fatal("issue", cmd, err)
	}
	noCommand(t, c)
	if _, err := c.ReceiveAction(t.Context(), cmd.ActionRef); err != nil {
		t.Fatal(err)
	}
	if h.result(t, v.ID, "running").Calls[0].Targets[0].State != "received" {
		t.Fatal("receipt")
	}
	if _, err := c.ReportResult(t.Context(), success(cmd)); err != nil {
		t.Fatal(err)
	}
	advance(2 * time.Second)
	if err := h.db.Write(t.Context(), h.ops.Tick); err != nil {
		t.Fatal(err)
	}
	done := h.result(t, v.ID, "success")
	if t0 := done.Calls[0].Targets[0]; t0.State != "succeeded" || t0.SentAt == 0 || t0.ReceivedAt == 0 || t0.FinishedAt == 0 || t0.Confirmation != "pending" {
		t.Fatal("result", t0)
	}
	if h.run(t, in, "success").ID != v.ID {
		t.Fatal("new effect on retry")
	}
	h.change(t, api.SceneChange{Action: "disable", Ref: &op.Ref})
	h.noCall(t, in)
	noCommand(t, c)
	h.result(t, v.ID, "success")
	history, err := h.ops.History(viewer, api.SceneHistory{InstanceID: op.Ref.InstanceID})
	if err != nil || len(history.Items) != 1 || len(history.Items[0].Calls[0].Targets) != 0 {
		t.Fatal("history", err, history)
	}
}

func TestSceneRestrictedCallerRevokedAtDelivery(t *testing.T) {
	h := roomDevices(t, nil)
	h.wireClock()
	op, c := h.single(t, h.sender(t))
	_, caller, grant := h.operator(t, "panel", "projects.read", "scenes.read", "scenes.run")
	in := callScene(op, `{"brightness":35}`)
	v, err := h.ops.Invoke(caller, in)
	if err != nil || len(v.Calls) != 1 || len(v.Calls[0].Targets) != 0 {
		t.Fatal("delegate", err, v)
	}
	if err := h.s.Withdraw(h.admin, withdraw(grant)); err != nil {
		t.Fatal(err)
	}
	noCommand(t, c)
	if _, err := h.ops.Get(caller, api.RunRef{ID: v.ID}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("reader revoked", err)
	}
	if got := h.result(t, v.ID, "failed").Calls[0].Targets[0]; got.State != "blocked" || got.SentAt != 0 {
		t.Fatal("sent", got)
	}
	if got, err := h.ops.Invoke(context.Background(), in); err == nil || got.ID != "" {
		t.Fatal("anonymous", err)
	}
}

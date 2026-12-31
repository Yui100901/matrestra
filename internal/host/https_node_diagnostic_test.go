//go:build complete

package host

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/https"
	"github.com/Yui100901/matrestra/internal/modules/identity"
	identities "github.com/Yui100901/matrestra/internal/modules/identity/app"
	op "github.com/Yui100901/matrestra/internal/modules/ops/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/sdk/terminal"
)

type diagnosticLab struct {
	wire terminal.Transport
	stop func()
	peer simulatedDevice
	*opsLab
	d          *deviceLab
	t          *testing.T
	c          *terminal.Client
	advance    func(time.Duration)
	agent, ssh api.OpsDiagnosticTarget
	n          int
}

func nodeDiagnostics(t *testing.T) *diagnosticLab {
	t.Helper()
	h := operations(t, identity.Bundle, https.Bundle)
	_, manager, _ := h.operator(t, "diagnosticadmin", "nodes.types", "nodes.create", "nodes.read", "identity.read", "identity.enroll", "identity.revoke", "identity.offline")
	_, h.actor, h.binding = h.operator(t, "diagnoser", "nodes.read", "ssh.read", "ssh.use", "ops.command", "ops.read", "identity.read", "ops.configure")
	create := func(name string) api.Node {
		v, err := nodeService(h.roleLab).Save(manager, api.SaveNode{Change: api.NodeChange{Action: "create", Name: name, TypeID: "builtin.server", Version: 1, Endpoints: []api.NodeEndpoint{}}})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	node, peer := create("出站节点"), create("对照节点")
	d := makeDeviceLab(t, h.roleLab, manager, node)
	advance := h.wireClock()
	send, _, _, stop := startChannel(t, h.roleLab)
	config, err := opsConfiguration()
	if err != nil {
		t.Fatal(err)
	}
	s, err := opsService(t.Context(), h.runtime(), startup{master: h.key}, config)
	if err != nil {
		t.Fatal(err)
	}
	// Real policy, lifecycle, HTTPS and worker. Only the SSH peer is a
	// deterministic test double, including the last guard before invocation.
	s.Freeze, s.Invoke = h.svc.Freeze, h.svc.Invoke
	h.svc = s
	h.worker = work.NewWorker(h.bus)
	s.Register(h.worker)
	h.worker.OnError = func(err error) { t.Error(err) }
	x := d.issue(t, false)
	c, err := terminal.New(terminal.Identity{KeyVersion: 1, Capability: 1}, x.key, send, h.bus.Now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.Enroll(t.Context(), device.Enrollment{Space: d.space, TypeID: node.TypeID, Code: x.invite.Code, Server: true}); err != nil {
		t.Fatal(err)
	}
	if err = c.ConnectNode(t.Context(), 0, terminal.NodeOptions{Diagnostics: true}); err != nil {
		t.Fatal(err)
	}
	return &diagnosticLab{wire: send, stop: stop, peer: x, opsLab: h, d: d, t: t, c: c, advance: advance,
		agent: api.OpsDiagnosticTarget{NodeID: node.ID, NodeRevision: node.Revision, Channel: "agent"},
		ssh:   api.OpsDiagnosticTarget{NodeID: peer.ID, NodeRevision: peer.Revision, Channel: "ssh"}}
}

func (h *diagnosticLab) change(targets ...api.OpsDiagnosticTarget) api.OpsDiagnosticChange {
	h.n++
	return api.OpsDiagnosticChange{RequestID: fmt.Sprintf("1212abcd-1234-4567-a999-%012d", h.n), Command: "uptime", Targets: targets}
}
func (h *diagnosticLab) review(in api.OpsDiagnosticChange) api.OpsDiagnosticApply {
	h.t.Helper()
	page, err := h.svc.DiagnosticPreview(h.actor, in)
	if err != nil || page.Ticket == nil || len(page.Items) != len(in.Targets) {
		h.t.Fatal("preview", err)
	}
	for _, v := range page.Items {
		if v.Status != "ready" {
			h.t.Fatal("not ready", v.Status, v.Reason)
		}
	}
	return api.OpsDiagnosticApply{Change: in, Token: page.Ticket.Token}
}
func (h *diagnosticLab) submit(targets ...api.OpsDiagnosticTarget) string {
	h.t.Helper()
	q := h.review(h.change(targets...))
	out, err := h.svc.DiagnosticApply(h.actor, q)
	if err != nil || len(out.Items) != len(targets) {
		h.t.Fatal("apply", err)
	}
	if _, err = h.svc.DiagnosticApply(h.actor, q); err == nil {
		h.t.Fatal("duplicate enqueue")
	}
	return out.Items[0].ID
}
func (h *diagnosticLab) read(id, node, status string) api.OpsDiagnosticReceipt {
	h.t.Helper()
	page, err := h.svc.DiagnosticRead(h.actor, api.OpsDiagnosticQuery{ID: id, NodeID: node})
	if err != nil || len(page.Items) != 1 || page.Items[0].Status != status {
		h.t.Fatalf("want %s, got %+v %v", status, page.Items, err)
	}
	return page.Items[0]
}
func (h *diagnosticLab) invoke(q device.DiagnosticRequest) (device.DiagnosticReply, error) {
	var reply device.DiagnosticReply
	err := h.c.Invoke(h.t.Context(), "diagnostic", q, &reply)
	return reply, err
}
func (h *diagnosticLab) step(mode, id, status string) device.DiagnosticReply {
	h.t.Helper()
	v, err := h.invoke(device.DiagnosticRequest{Mode: mode, ID: id})
	if err != nil || v.Status != status {
		h.t.Fatal(mode, v.Status, err)
	}
	return v
}

func TestHTTPSNodeDiagnosticMixed(t *testing.T) {
	h := nodeDiagnostics(t)
	ctx := t.Context()
	id := h.submit(h.agent, h.ssh)
	h.worker.Cycle(ctx)
	ssh := h.read(id, h.ssh.NodeID, "success")
	if len(h.calls) != 1 || h.calls[0] != h.ssh.NodeID || strings.Contains(ssh.Output, "private") || !strings.Contains(ssh.Output, "已脱敏") {
		t.Fatal("SSH isolation")
	}
	if p, err := h.svc.DiagnosticPreview(h.actor, h.change(h.agent)); err != nil || p.Items[0].Reason != "busy" {
		t.Fatal("second concurrent command", err)
	}
	// Send independent signed requests directly to the test listener,
	// avoiding the serializing mutex inside an individual SDK client.
	ch := make(chan string, 2)
	for range 2 {
		packet := h.packet(`{"mode":"pull"}`)
		go func() {
			res, err := h.wire(ctx, packet)
			var reply device.DiagnosticReply
			if err != nil || res.Code != device.OK || device.Decode(res.Body, &reply) != nil {
				t.Error("concurrent request failed", err)
			}
			ch <- reply.Status
		}()
	}
	if a, b := <-ch, <-ch; !(a == "offered" && b == "idle" || b == "offered" && a == "idle") {
		t.Fatal("offers", a, b)
	}
	h.step("start", id, "running")
	if _, err := h.invoke(device.DiagnosticRequest{Mode: "start", ID: id}); err == nil {
		t.Fatal("duplicate start")
	}
	if v, err := h.svc.DiagnosticCancel(h.actor, api.OpsDiagnosticQuery{ID: id, NodeID: h.agent.NodeID}); err != nil || v.Items[0].Status != "running" {
		t.Fatal("false cancellation", err)
	}
	if err := h.c.Disconnect(ctx); err != nil {
		t.Fatal(err)
	}
	h.advance(16 * time.Second)
	h.read(id, h.agent.NodeID, "unknown")
	if err := h.c.ConnectNode(ctx, 0, terminal.NodeOptions{Diagnostics: true}); err != nil {
		t.Fatal(err)
	}
	h.step("pull", "", "idle")
	h.step("query", id, "unknown")
	seconds := int64(72)
	q := device.DiagnosticRequest{Mode: "result", ID: id, Result: &device.DiagnosticResult{Status: "success", Seconds: &seconds}}
	for range 2 {
		if v, err := h.invoke(q); err != nil || v.Status != "success" {
			t.Fatal("result", err)
		}
	}
	seconds++
	if _, err := h.invoke(q); err == nil {
		t.Fatal("different result accepted")
	}
	if v := h.read(id, h.agent.NodeID, "success"); v.Output != "运行时间 72 秒" || v.Generation == h.c.Generation() {
		t.Fatal("lost original generation")
	}
	if logs, err := h.bus.History(ctx, h.d.space, id); err != nil || len(logs) < 9 {
		t.Fatal("missing audit", err)
	}
	_, peer, _ := h.operator(t, "peerdiagnostic", "ops.read", "identity.read", "nodes.read")
	if _, err := h.svc.DiagnosticRead(peer, api.OpsDiagnosticQuery{ID: id}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("peer saw receipt", err)
	}
}

func TestHTTPSNodeDiagnosticBoundaries(t *testing.T) {
	h := nodeDiagnostics(t)
	ctx := t.Context()
	other := h.agent
	other.Channel = "ssh"
	for _, q := range []api.OpsDiagnosticChange{h.change(h.agent, other), h.change(make([]api.OpsDiagnosticTarget, 33)...), h.change(), h.change(api.OpsDiagnosticTarget{Channel: "other", NodeID: h.agent.NodeID, NodeRevision: 1})} {
		if _, err := h.svc.DiagnosticPreview(h.actor, q); err == nil {
			t.Fatal("invalid target accepted")
		}
	}
	in := h.change(h.agent)
	in.Command = "uptime --anything"
	if _, err := h.svc.DiagnosticPreview(h.actor, in); err == nil {
		t.Fatal("unapproved command")
	}
	q := h.review(h.change(h.agent))
	q.Change.Command = "disk"
	if _, err := h.svc.DiagnosticApply(h.actor, q); err == nil {
		t.Fatal("changed command")
	}
	q = h.review(h.change(h.agent))
	if err := h.c.Disconnect(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.DiagnosticApply(h.actor, q); err == nil {
		t.Fatal("stale session")
	}
	if p, err := h.svc.DiagnosticPreview(h.actor, h.change(h.agent)); err != nil || p.Items[0].Status != "offline" {
		t.Fatal("offline", err)
	}
	if err := h.c.ConnectServer(ctx, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := h.invoke(device.DiagnosticRequest{Mode: "pull"}); err == nil {
		t.Fatal("identity alone received tasks")
	}
	if h.c.Disconnect(ctx) != nil || h.c.ConnectNode(ctx, 0, terminal.NodeOptions{Diagnostics: true}) != nil {
		t.Fatal("opt in")
	}
	id := h.submit(h.agent)
	h.step("pull", "", "offered")
	if page, err := h.svc.DiagnosticCancel(h.actor, api.OpsDiagnosticQuery{ID: id, NodeID: h.agent.NodeID}); err != nil || page.Items[0].Status != "cancelled" {
		t.Fatal("cancel", err)
	}
	if _, err := h.invoke(device.DiagnosticRequest{Mode: "start", ID: id}); err == nil {
		t.Fatal("cancelled start")
	}
	id = h.submit(h.agent)
	h.advance(46 * time.Second)
	h.step("pull", "", "timeout")
	h.read(id, h.agent.NodeID, "timeout")
	id = h.submit(h.agent)
	h.step("pull", "", "offered")
	if err := h.db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error { return op.BeforeResume(ctx, tx) }); err != nil {
		t.Fatal(err)
	}
	h.read(id, h.agent.NodeID, "unknown")
	if _, err := h.invoke(device.DiagnosticRequest{Mode: "start", ID: id}); err == nil {
		t.Fatal("restored start")
	}
	id = h.submit(h.agent, h.ssh)
	h.step("pull", "", "offered")
	if err := h.s.Withdraw(h.admin, withdraw(h.binding)); err != nil {
		t.Fatal(err)
	}
	h.step("start", id, "rejected")
	h.worker.Cycle(ctx)
	if len(h.calls) != 0 {
		t.Fatal("revoked SSH")
	}
	if _, err := h.svc.DiagnosticRead(h.actor, api.OpsDiagnosticQuery{ID: id}); err == nil {
		t.Fatal("revoked receipt")
	}
}

func (h *diagnosticLab) packet(body string) []byte {
	h.t.Helper()
	req := h.peer.request("diagnostic")
	if err := h.db.View(h.t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		v, err := identities.ByNode(ctx, tx, h.d.space, h.agent.NodeID)
		req.Session, req.Generation = v.SessionID, v.Generation
		return err
	}); err != nil {
		h.t.Fatal(err)
	}
	req.Body = json.RawMessage(body)
	return h.peer.sign(h.t, req)
}

func TestHTTPSNodeDiagnosticPolicy(t *testing.T) {
	h := nodeDiagnostics(t)
	ctx := t.Context()
	for _, raw := range []string{`{"mode":"pull","args":["unapproved"]}`, `{"mode":"pull","input":"` + strings.Repeat("a", 1100) + `"}`} {
		if reply, err := h.wire(ctx, h.packet(raw)); err != nil || reply.Code != device.Invalid {
			t.Fatal("unexpected input accepted", err)
		}
	}
	old := h.packet(`{"mode":"pull"}`)
	if h.c.Disconnect(ctx) != nil || h.c.ConnectNode(ctx, 0, terminal.NodeOptions{Diagnostics: true}) != nil {
		t.Fatal("reconnect")
	}
	id := h.submit(h.agent, h.ssh)
	if reply, err := h.wire(ctx, old); err != nil || reply.Code != device.Denied {
		t.Fatal("old session delivered")
	}
	h.step("pull", "", "offered")
	for _, target := range []api.OpsDiagnosticTarget{h.agent, h.ssh} {
		settings, err := h.svc.Settings(h.actor, api.NodeRef{ID: target.NodeID})
		if err != nil {
			t.Fatal(err)
		}
		policy := settings.Policy
		policy.Disabled = []string{"uptime"}
		ticket, err := h.svc.SettingsReview(h.actor, policy)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = h.svc.SettingsApply(h.actor, api.OpsSettingsApply{Policy: policy, Token: ticket.Token}); err != nil {
			t.Fatal(err)
		}
	}
	h.step("start", id, "rejected")
	h.worker.Cycle(ctx)
	if len(h.calls) != 0 {
		t.Fatal("disabled SSH command executed")
	}
	h.read(id, h.ssh.NodeID, "rejected")
	page, err := h.svc.DiagnosticPreview(h.actor, h.change(h.agent, h.ssh))
	if err != nil || page.Items[0].Reason != "policy" || page.Items[1].Reason != "policy" {
		t.Fatal("operator policy ignored", err)
	}
	_, foreign := h.scheduledSpace(t)
	if _, err = h.svc.DiagnosticRead(foreign, api.OpsDiagnosticQuery{ID: id}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("cross-space read", err)
	}
	if _, err = h.svc.DiagnosticPreview(foreign, h.change(h.agent)); err == nil {
		t.Fatal("cross-space preview")
	}
	h.activate(t, "ops", false)
	if _, err = h.invoke(device.DiagnosticRequest{Mode: "pull"}); err == nil || h.c.Renew(ctx) != nil {
		t.Fatal("ops disabled")
	}
}

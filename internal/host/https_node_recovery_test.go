//go:build complete

package host

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/https"
	identities "github.com/Yui100901/matrestra/internal/modules/identity/app"
	"github.com/Yui100901/matrestra/internal/modules/logs"
	"github.com/Yui100901/matrestra/internal/modules/ops"
	op "github.com/Yui100901/matrestra/internal/modules/ops/app"
	"github.com/Yui100901/matrestra/internal/modules/services"
	"github.com/Yui100901/matrestra/internal/modules/ssh"
	"github.com/Yui100901/matrestra/internal/modules/telemetry"
	"github.com/Yui100901/matrestra/internal/modules/vault"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/sdk/terminal"
)

func TestHTTPSNodeRestartAndTrust(t *testing.T) {
	h := serverLab(t)
	ctx := t.Context()
	h.wireClock()
	cfg, pool := tlsFixture(t)
	send, origin, _, stop := startConfiguredChannel(t, h.roleLab, cfg, pool)
	cfg.DeviceListen = strings.TrimPrefix(origin, "https://")
	x := h.issue(t, false)
	c, err := terminal.New(terminal.Identity{KeyVersion: 1, Capability: 1}, x.key, send, func() time.Time { return h.bus.Now() })
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.Enroll(ctx, device.Enrollment{TypeID: h.node.TypeID, Space: h.space, Code: x.invite.Code, Server: true}); err != nil {
		t.Fatal(err)
	}
	if err = c.ConnectServer(ctx, 0); err != nil {
		t.Fatal(err)
	}
	first := c.Generation()
	stop()
	if err = c.Renew(ctx); !errors.Is(err, terminal.ErrTransport) || c.Generation() != first {
		t.Fatal("short outage", err)
	}
	// Restart both storage and the actual listener at the same origin.
	h.reopen()
	attachRecovered(t, h.roleLab, h.lab)
	advance := h.wireClock()
	advance(25 * time.Second)
	_, _, _, stop = startConfiguredChannel(t, h.roleLab, cfg, pool)
	if err = c.Renew(ctx); err != nil || c.Generation() != first {
		t.Fatal("durable session", err)
	}
	for _, skew := range []time.Duration{-device.Lifetime, device.FutureSkew + time.Second} {
		q := device.NewRequest(h.bus.Now().Add(skew), "probe", 1, 1)
		if r, err := send(ctx, x.sign(t, q)); err != nil || r.Code != device.Expired || r.Session != "" || len(r.Body) != 0 {
			t.Fatal("clock skew", r.Code, err)
		}
	}
	if c.Renew(ctx) != nil || c.Generation() != first {
		t.Fatal("clock correction")
	}
	advance(device.SessionIdle + time.Second)
	if !errors.Is(c.Renew(ctx), terminal.ErrSession) || c.ConnectServer(ctx, first) != nil || c.Generation() != first+1 {
		t.Fatal("rechallenge after expiry")
	}
	if err = c.Disconnect(ctx); err != nil {
		t.Fatal(err)
	}
	stop()
	// Replace the test trust anchor. Retaining the old trust must fail
	// before sending an authenticated request; a deliberate update works.
	next, roots := tlsFixture(t)
	next.DeviceListen = cfg.DeviceListen
	updated, _, _, _ := startConfiguredChannel(t, h.roleLab, next, roots)
	if err = c.ConnectServer(ctx, 0); !errors.Is(err, device.ErrInvalid) || c.Generation() != 0 {
		t.Fatal("accepted untrusted replacement", err)
	}
	resumed, err := terminal.New(c.Identity(), x.key, updated, h.bus.Now)
	if err != nil || resumed.ConnectServer(ctx, 0) != nil || resumed.Generation() <= first+1 || resumed.Disconnect(ctx) != nil {
		t.Fatal("explicit trust update", err)
	}
}

func (h *diagnosticLab) requireAudit(id, node, action, outcome string) {
	h.t.Helper()
	history, err := h.bus.History(h.t.Context(), h.d.space, id)
	if err != nil {
		h.t.Fatal(err)
	}
	var matches int
	for _, v := range history {
		if v.Action == action && v.Target == node && v.Outcome == outcome && v.Subject != "" && v.Actor != "" {
			matches++
		}
	}
	if matches != 1 {
		h.t.Fatalf("expected one %s audit record, got %d", action, matches)
	}
}

func TestHTTPSNodeDiagnosticDrain(t *testing.T) {
	h := nodeDiagnostics(t)
	id := h.submit(h.agent, h.ssh)
	h.step("pull", "", "offered")
	h.step("start", id, "running")
	for range 2 {
		if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
			return op.DrainSpace(ctx, tx, h.d.space, h.bus.Now().UnixMilli())
		}); err != nil {
			t.Fatal(err)
		}
	}
	h.worker.Cycle(t.Context())
	if len(h.calls) != 0 {
		t.Fatal("queued SSH executed on drain")
	}
	h.read(id, h.agent.NodeID, "unknown")
	h.read(id, h.ssh.NodeID, "cancelled")
	h.requireAudit(id, h.agent.NodeID, "ops.diagnostic.agent.unknown", "unknown")
	h.requireAudit(id, h.ssh.NodeID, "ops.diagnostic.ssh.cancelled", "ok")
	q := api.AuditQuery{Field: "cause", Query: id}
	if _, err := h.s.SearchAudit(h.actor, q); !errors.Is(err, access.ErrDenied) {
		t.Fatal("diagnostic operator obtained audit access", err)
	}
	_, auditor, _ := h.operator(t, "diagnosticauditor", "platform.audit")
	page, err := h.s.SearchAudit(auditor, q)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]int{}
	for _, entry := range page.Items {
		if entry.Cause != id {
			t.Fatal("unrelated trace")
		}
		seen[entry.Action]++
	}
	for _, action := range []string{"ops.diagnostic.accept", "ops.diagnostic.ssh.cancelled", "ops.diagnostic.agent.unknown"} {
		if seen[action] != 1 {
			t.Fatal("missing or duplicate audit entry", action, seen[action])
		}
	}
}

func TestHTTPSNodeSnapshotRecovery(t *testing.T) {
	h := nodeDiagnostics(t)
	ctx := t.Context()
	id := h.submit(h.agent)
	h.step("pull", "", "offered")
	previous := h.packet(`{"mode":"pull"}`)
	restore := recoverySnapshot(t, h.lab)
	h.step("start", id, "running")
	seconds := int64(55)
	result := device.DiagnosticRequest{Mode: "result", ID: id, Result: &device.DiagnosticResult{Status: "success", Seconds: &seconds}}
	if v, err := h.invoke(result); err != nil || v.Status != "success" {
		t.Fatal("original operation", err)
	}
	h.read(id, h.agent.NodeID, "success")
	applyDevice(t, h.d.device, h.d.manager, deviceChange(h.d.node, h.d.currentDevice(t).Revision, "revoke"))
	h.stop()
	r := restore()
	resumeRecovered(t, r)
	attachRecovered(t, h.roleLab, r)
	h.svc.Runtime = h.runtime()
	h.actor = mustLogin(t, h.s, "east", "diagnoser", operatorProof().Password)
	worker := work.NewWorker(r.bus)
	h.svc.Register(worker)
	worker.Cycle(ctx)
	if v := h.read(id, h.agent.NodeID, "unknown"); v.Reason != "interrupted" || v.Output != "" || len(h.calls) != 0 {
		t.Fatal("replayed operation or fabricated result")
	}
	if err := r.db.View(ctx, func(ctx context.Context, tx *sql.Tx) error {
		v, err := identities.ByNode(ctx, tx, h.d.space, h.agent.NodeID)
		if err == nil && (v.State != "paused" || v.SessionID != "" || v.AgentDiagnostics || v.Generation <= h.c.Generation()) {
			return errors.New("restored identity is live")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	send, _, _, _ := startChannel(t, h.roleLab)
	if v, err := send(ctx, previous); err != nil || v.Code != device.Denied {
		t.Fatal("old session", v.Code, err)
	}
	c, err := terminal.New(h.c.Identity(), h.peer.key, send, h.bus.Now)
	if err != nil || !errors.Is(c.ConnectNode(ctx, 0, terminal.NodeOptions{Diagnostics: true}), terminal.Rejection{Code: device.Denied}) {
		t.Fatal("old identity resumed")
	}
	h.read(id, h.agent.NodeID, "unknown")
	h.requireAudit(id, h.agent.NodeID, "ops.diagnostic.agent.unknown", "unknown")
}

func nodeLicenseLab(t *testing.T) *licenseLab {
	t.Helper()
	return licenseFixture(t, https.Bundle, telemetry.Bundle, vault.Bundle, ssh.Bundle, services.Bundle, logs.Bundle, ops.Bundle)
}

func enrollServer(t *testing.T, h *licenseLab, send terminal.Transport, name string) *terminal.Client {
	t.Helper()
	n, err := nodeService(h.roleLab).Save(h.manager, api.SaveNode{Change: api.NodeChange{Action: "create", Name: name,
		TypeID: "builtin.server", Version: 2, Endpoints: []api.NodeEndpoint{}}})
	if err != nil {
		t.Fatal(err)
	}
	x := makeDeviceLab(t, h.roleLab, h.manager, n).issue(t, false)
	c, err := terminal.New(terminal.Identity{KeyVersion: 1, Capability: 2}, x.key, send, h.bus.Now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.Enroll(t.Context(), device.Enrollment{Space: h.space, TypeID: n.TypeID, Code: x.invite.Code, Server: true}); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestHTTPSNodeCommercialIsolation(t *testing.T) {
	h := nodeLicenseLab(t)
	send, _, _, _ := startChannel(t, h.roleLab)
	ctx := t.Context()
	key := h.writeLicense(t, h.issueChange(1)).Keys[0]
	holder := h.online(t, send, "独立软件", key)
	subscription := func(occupied int) {
		t.Helper()
		v, err := holder.Subscription(ctx, holder.ref)
		if err != nil || v.State != "active" || v.Binding != holder.binding || (v.SeatUntil > 0) != (occupied == 1) {
			t.Fatal("subscription changed", err)
		}
		h.seats(t, key.ID, occupied)
	}
	subscription(0)
	c := enrollServer(t, h, send, "独立代理")
	if err := c.ConnectNode(ctx, 0, terminal.NodeOptions{Metrics: true, Diagnostics: true}); err != nil {
		t.Fatal(err)
	}
	subscription(0)
	if _, err := holder.pulse(ctx, false); err != nil {
		t.Fatal(err)
	}
	subscription(1)
	if _, err := c.Subscription(ctx, holder.ref); err == nil {
		t.Fatal("server read software subscription")
	}
	if err := c.Invoke(ctx, "heartbeat", device.Heartbeat{Binding: holder.binding}, nil); err == nil {
		t.Fatal("server obtained software seat")
	}
	if err := holder.Invoke(ctx, "diagnostic", device.DiagnosticRequest{Mode: "pull"}, nil); err == nil {
		t.Fatal("software installation received diagnostics")
	}
	if c.Renew(ctx) != nil || holder.check(ctx, "edit", 2) != nil {
		t.Fatal("cross-channel invalidation")
	}
	// A suspended listener must not advertise the session's opt-ins.
	h.activate(t, "https", false)
	current := func() api.Device {
		t.Helper()
		all, err := h.device.List(h.manager)
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range all {
			if v.ID == c.Identity().ID {
				return v
			}
		}
		t.Fatal("missing server")
		return api.Device{}
	}
	if v := current(); v.ChannelReady || v.AgentMetrics || v.AgentDiagnostics || v.NodeAgent || v.AgentLastSeen == 0 {
		t.Fatal("disabled channel still advertising agent capabilities")
	}
	h.activate(t, "https", true)
	if c.Disconnect(ctx) != nil || holder.check(ctx, "edit", 2) != nil {
		t.Fatal("cross-channel invalidation")
	}
	subscription(1)
	if holder.Disconnect(ctx) != nil {
		t.Fatal("software disconnect")
	}
	h.seats(t, key.ID, 0)
}

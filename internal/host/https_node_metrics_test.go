//go:build sensors || complete

package host

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/catalog"
	"github.com/Yui100901/matrestra/internal/modules/https"
	"github.com/Yui100901/matrestra/internal/modules/identity"
	"github.com/Yui100901/matrestra/internal/modules/nodes"
	"github.com/Yui100901/matrestra/internal/modules/telemetry"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/sdk/terminal"
)

func TestHTTPSNodeMetrics(t *testing.T) {
	h := featureFixture(t, catalog.Bundle, nodes.Bundle, identity.Bundle, https.Bundle, telemetry.Bundle)
	_, manager, _ := h.operator(t, "registrar", "nodes.types", "nodes.create", "nodes.read", "nodes.manage", "identity.read", "identity.enroll", "identity.revoke")
	_, viewer, _ := h.operator(t, "observer", "telemetry.read")
	inv := nodeService(h)
	change := api.NodeChange{Action: "create", Name: "内置服务器", TypeID: "builtin.server", Version: 1, Endpoints: []api.NodeEndpoint{}}
	n, err := inv.Save(manager, api.SaveNode{Change: change})
	if err != nil {
		t.Fatal(err)
	}
	change.Action, change.ID, change.Revision, change.Version = "update", n.ID, n.Revision, 2
	before := makeDeviceLab(t, h, manager, n)
	old := before.issue(t, false)
	if _, err = inv.Preview(manager, change); !errors.Is(err, access.ErrConflict) {
		t.Fatal("upgrade with active invitation", err)
	}
	revoked := applyDevice(t, before.device, manager, deviceChange(n, old.invite.Device.Revision, "revoke"))
	ticket, err := inv.Review(manager, api.NodeReview{Change: change})
	if err != nil {
		t.Fatal(err)
	}
	n, err = inv.Save(manager, api.SaveNode{Change: change, Token: ticket.Token})
	if err != nil || n.ID != change.ID || n.Version != 2 {
		t.Fatal("upgrade", err)
	}
	d := makeDeviceLab(t, h, manager, n)
	advance := h.wireClock()
	send, _, _, _ := startChannel(t, h)
	ref := api.NodeRef{ID: n.ID}
	key, pub := keyPair(t)
	invitation := applyDevice(t, d.device, manager, invite(n, revoked.Device.Revision, pub, false))
	c, err := terminal.New(terminal.Identity{KeyVersion: invitation.Device.KeyVersion, Capability: 2}, key, send, h.bus.Now)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if _, err = c.Enroll(ctx, device.Enrollment{Space: d.space, TypeID: n.TypeID, Code: invitation.Code, Server: true}); err != nil {
		t.Fatal(err)
	}
	if err = c.ConnectServer(ctx, 0); err != nil {
		t.Fatal(err)
	}
	v := device.Observation{ID: rand.Text(), Sequence: 1, Quality: "good", Key: "cpu", Value: json.RawMessage("48.5"), SampledAt: h.now.UnixMilli()}
	if _, err = c.ReportProperty(ctx, v); !errors.Is(err, terminal.Rejection{Code: device.BusinessDenied}) || c.Renew(ctx) != nil {
		t.Fatal("metrics not opted in")
	}
	connect := func() {
		if c.Disconnect(ctx) != nil || c.ConnectNode(ctx, 0, terminal.NodeOptions{Metrics: true}) != nil || !d.currentDevice(t).AgentMetrics {
			t.Fatal("opt in")
		}
	}
	connect()
	first, err := c.ReportProperty(ctx, v)
	if err != nil || first.Disposition != "current" {
		t.Fatal("first", err)
	}
	if next, err := c.ReportProperty(ctx, v); err != nil || !next.Duplicate || next.RecordID != first.RecordID {
		t.Fatal("duplicate")
	}
	v.ID = rand.Text()
	v.SampledAt--
	if r, err := c.ReportProperty(ctx, v); err != nil || r.Disposition != "history" {
		t.Fatal("out of order")
	}
	v.Key = "process_args"
	if _, err := c.ReportProperty(ctx, v); err == nil {
		t.Fatal("unexpected field")
	}
	svc := telemetryService(h.runtime())
	if _, err := svc.Properties(manager, ref); !errors.Is(err, access.ErrDenied) {
		t.Fatal("identity grants telemetry")
	}
	advance(151 * time.Second)
	view, err := svc.Properties(viewer, ref)
	if err != nil || len(view.Properties) != 8 || view.Properties[2].Actual == nil || !view.Properties[2].Actual.Stale {
		t.Fatal("expired reading", err)
	}
	connect()
	view, err = svc.Properties(viewer, ref)
	if err != nil || !view.WaitingForReport || view.Properties[2].Actual != nil {
		t.Fatal("old sample revived")
	}
	h.activate(t, "telemetry", false)
	v.ID, v.Key, v.SampledAt = rand.Text(), "cpu", h.now.UnixMilli()
	if _, err := c.ReportProperty(ctx, v); err == nil || c.Renew(ctx) != nil {
		t.Fatal("disabled module impaired renewal")
	}
	h.activate(t, "telemetry", true)
	if _, err := c.ReportProperty(ctx, v); err != nil {
		t.Fatal("resume", err)
	}
	applyDevice(t, d.device, manager, deviceChange(n, d.currentDevice(t).Revision, "revoke"))
	if _, err := c.ReportProperty(ctx, v); err == nil {
		t.Fatal("revoked")
	}
}

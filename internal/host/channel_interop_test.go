//go:build complete

package host

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/internal/modules/actions"
	"github.com/Yui100901/matrestra/internal/modules/https"
	"github.com/Yui100901/matrestra/internal/modules/mqtt"
	"github.com/Yui100901/matrestra/internal/modules/wss"
	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/sdk/terminal"
)

func TestMQTTThreeChannelsOneCommercialBinding(t *testing.T) {
	ctx := t.Context()
	h := licenseFixture(t, https.Bundle, wss.Bundle, mqtt.Bundle)
	advance := h.wireClock()
	key := h.writeLicense(t, h.issueChange(1)).Keys[0]
	var send terminal.Transport
	x := h.inviteClient(t, func(ctx context.Context, p []byte) (device.Response, error) { return send(ctx, p) }, "同一实例")
	n, b := new(nativeTest), new(brokerLab)
	native, _ := n.start(t, h.roleLab, x.device.invite)
	queue, _ := b.start(t, h.roleLab, x.device.invite)
	post, err := terminal.NewHTTPS("https"+strings.TrimPrefix(n.origin, "wss"), n.roots)
	if err != nil {
		t.Fatal(err)
	}
	send = queue
	x.login(t)
	claim := x.claim(key.Key)
	a, err := x.Activate(ctx, claim)
	if err != nil {
		t.Fatal(err)
	}
	seat := wireSeat{x, a.Binding(x.ref)}
	generation := x.reply.Generation
	for i, transport := range []terminal.Transport{queue, native, post, b.dial(t, true).Exchange} {
		send = transport
		if i > 0 {
			if err := x.Connect(ctx); err != nil {
				t.Fatal(i, err)
			}
			if x.reply.Generation != generation+1 {
				t.Fatal("generation", i)
			}
			generation++
		}
		h.seats(t, key.ID, 0)
		expectRejection(t, seat.check(ctx, "edit", 2), device.BusinessDenied)
		if v, err := x.Activate(ctx, claim); err != nil || v.Binding(x.ref) != seat.binding {
			t.Fatal("changed binding", i, err)
		}
		if _, err := seat.pulse(ctx, false); err != nil {
			t.Fatal("heartbeat", i, err)
		}
		if err := seat.check(ctx, "edit", 2); err != nil {
			t.Fatal("entitlement", i, err)
		}
		expectRejection(t, seat.check(ctx, "control", 1), device.BusinessDenied)
		if v := h.seats(t, key.ID, 1); len(v.Bindings) != 1 {
			t.Fatal("duplicated binding")
		}
		advance(time.Minute)
		if err := x.Renew(ctx); err != nil {
			t.Fatal(err)
		}
		if i == 3 {
			advance(time.Minute)
			h.seats(t, key.ID, 0)
			expectRejection(t, seat.check(ctx, "edit", 2), device.BusinessDenied)
		}
	}
}

func TestMQTTThreeChannelsSharedObservationsAndActions(t *testing.T) {
	ctx := t.Context()
	b := new(brokerLab)
	h := transportFixture(t, mqtt.Bundle, b.start, actions.Bundle, https.Bundle, wss.Bundle)
	post, addr, roots, _ := startChannel(t, h.roleLab)
	n := &nativeTest{origin: "wss" + strings.TrimPrefix(addr, "https"), roots: roots}
	s := controls(t, h.roleLab)
	_, actor, _ := h.operator(t, "controller", "actions.read", "actions.run")
	r := h.value("brightness", "35", 1)
	ev := h.value("alert", `{"hot":true}`, 1)
	var before *device.Command
	var recordID, eventID string
	for i, route := range []struct {
		name string
		send terminal.Transport
	}{{"mqtt", b.first.Exchange}, {"wss", n.dial(t).Exchange}, {"https", post}} {
		h.redirect(route.send)
		if i > 0 {
			if err := h.client.Connect(ctx); err != nil {
				t.Fatal(route.name, err)
			}
			if _, err := h.client.ReportResult(ctx, success(before)); err == nil {
				t.Fatal("stale result")
			}
			if v, err := h.client.QueryAction(ctx, before.OperationID); err != nil || v.State != "succeeded" {
				t.Fatal(v, err)
			}
		}
		currentConnection(t, h, route.name)
		p := h.report(t, r, "current")
		event, err := h.client.ReportEvent(ctx, ev)
		if err != nil || event.Duplicate != (i > 0) || p.Duplicate != (i > 0) {
			t.Fatal("replay", route.name, err)
		}
		if i > 0 && (recordID != p.RecordID || eventID != event.RecordID) {
			t.Fatal("new stored observation")
		}
		recordID, eventID = p.RecordID, event.RecordID
		if _, err := h.client.ReportProperty(ctx, h.value("restricted", "3", 2)); err == nil {
			t.Fatal("bypassed denial")
		}
		op := submitAction(t, s, actor, dim(h.node))
		if op.Preview.Channel != route.name {
			t.Fatal("dispatch route")
		}
		before = poll(t, h, op.ID)
		view := currentConnection(t, h, route.name)
		if view.Delivery != "issued" || view.DeliveryAt == 0 || !view.ChannelReady {
			t.Fatal("missing dispatch diagnostic")
		}
		if _, err := h.client.ReceiveAction(ctx, before.ActionRef); err != nil {
			t.Fatal(err)
		}
		if view := currentConnection(t, h, route.name); view.Delivery != "received" {
			t.Fatal("missing device receipt")
		}
		for range 2 {
			if v, err := h.client.ReportResult(ctx, success(before)); err != nil || v.State != "succeeded" {
				t.Fatal("settlement", v, err)
			}
		}
		poll(t, h, "")
		if view := currentConnection(t, h, route.name); view.Delivery != "returned" {
			t.Fatal("empty poll replaced result")
		}
		var count int
		if err := h.db.Read().QueryRowContext(ctx, "SELECT count(*) FROM audit_records WHERE cause=? AND action='actions.result.succeeded'", op.ID).Scan(&count); err != nil || count != 1 {
			t.Fatal("settlement audit", count, err)
		}
	}
	b.stop()
	if err := h.client.Renew(ctx); err != nil {
		t.Fatal("broker outage affected HTTPS", err)
	}
	h.redirect(n.dial(t).Exchange)
	if err := h.client.Connect(ctx); err != nil {
		t.Fatal("broker outage affected native WSS", err)
	}
}

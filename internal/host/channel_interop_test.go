//go:build iot || rooms || complete

package host

import (
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/internal/modules/actions"
	"github.com/Yui100901/matrestra/internal/modules/https"
	"github.com/Yui100901/matrestra/internal/modules/mqtt"
	"github.com/Yui100901/matrestra/internal/modules/wss"
	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/sdk/terminal"
)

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
		t.Logf("route=%s reading=%s event=%s operation=%s settlements=%d", route.name, recordID, eventID, op.ID, count)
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

//go:build complete

package host

import (
	"context"
	"strings"
	"testing"
	"time"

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
		if v, err := x.Subscription(ctx, x.ref); err != nil || v.Binding != seat.binding || v.SeatUntil != 0 {
			t.Fatal("subscription on a fresh session", i, err)
		}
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

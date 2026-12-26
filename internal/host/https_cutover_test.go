//go:build license || complete

package host

import (
	"errors"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/internal/modules/https"
	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/sdk/terminal"
)

// The test fixture stands in for secure installation storage. A replacement
// client retains its device identity and public binding only, never a session,
// offline window or license key. The old instance must lose access immediately.
func TestHTTPSCutoverClientColdStart(t *testing.T) {
	h := licenseFixture(t, https.Bundle)
	ctx := t.Context()
	advance := h.wireClock()
	send, _, _, _ := startChannel(t, h.roleLab)
	key := h.writeLicense(t, h.cutover()).Keys[0]
	a := h.online(t, send, "冷启", key)
	b := h.online(t, send, "在线", key)
	c := h.online(t, send, "排队", key)
	for _, x := range []wireSeat{a, b} {
		if _, err := x.pulse(ctx, false); err != nil {
			t.Fatal(err)
		}
	}
	_, err := c.pulse(ctx, false)
	expectRejection(t, err, device.SeatQuota)
	initial := h.seats(t, key.ID, 2).License
	advance(30 * time.Second)
	fresh, err := terminal.New(a.Identity(), a.device.key, send, h.bus.Now)
	if err != nil {
		t.Fatal(err)
	}
	feature := device.Feature{Key: "edit", Capability: 2}
	if err = fresh.Authorize(ctx, a.binding, feature); !errors.Is(err, terminal.ErrSession) {
		t.Fatal("cold start trusted a previous grant", err)
	}
	if err = fresh.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	h.seats(t, key.ID, 1)
	expectRejection(t, a.check(ctx, "edit", 2), device.Denied)
	expectRejection(t, fresh.Authorize(ctx, a.binding, feature), device.BusinessDenied)
	if _, err := c.pulse(ctx, false); err != nil {
		t.Fatal(err)
	}
	_, err = fresh.Heartbeat(ctx, a.binding)
	expectRejection(t, err, device.SeatQuota)
	h.seats(t, key.ID, 2)
	if err := c.Disconnect(ctx); err != nil {
		t.Fatal(err)
	}
	lease, err := fresh.Heartbeat(ctx, a.binding)
	if err != nil || lease.LicenseUntil != initial.ExpiresAt {
		t.Fatal("deadline moved on restart", err)
	}
	if err := fresh.Authorize(ctx, a.binding, feature); err != nil {
		t.Fatal(err)
	}
	if view := h.seats(t, key.ID, 2); len(view.Bindings) != 3 || view.License.ActivatedAt != initial.ActivatedAt {
		t.Fatal("restart created another binding or restarted remaining time")
	}
	t.Log("new SDK instance, no cached session or grant, old session rejected, queued client reacquired, peak 2 seats, same license deadline and 3 bindings")
}

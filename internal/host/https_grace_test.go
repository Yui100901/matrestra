//go:build license || complete

package host

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/https"
	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/sdk/terminal"
)

func TestHTTPSClientGraceAndRecovery(t *testing.T) {
	h := licenseFixture(t, https.Bundle)
	ctx := t.Context()
	advance := h.wireClock()
	send, _, _, _ := startChannel(t, h.roleLab)
	h.productA = h.submit(t, h.productA, api.ProductChange{Action: "policy", Grace: true, Features: sampleFeatures()})
	issue := h.issueChange(1)
	issue.Terms.Entitlements = []string{"pro", "control"}
	issue.Terms.DurationSeconds = 180
	key := h.writeLicense(t, issue).Keys[0]
	connected := true
	link := func(ctx context.Context, b []byte) (device.Response, error) {
		if !connected {
			return device.Response{}, terminal.ErrTransport
		}
		return send(ctx, b)
	}
	x := h.online(t, link, "离线客户端", key)
	b := x.binding
	edit := device.Feature{Key: "edit", Capability: 2}
	control := device.Feature{Key: "control", Capability: 1}
	assertLocal := func(allowed bool) {
		t.Helper()
		if x.OfflineAllowed(b, edit) != allowed || x.OfflineAllowed(b, control) || x.OfflineAllowed(b, device.Feature{Key: "edit", Capability: 1}) {
			t.Fatalf("local scope, expected edit=%t", allowed)
		}
	}
	heartbeat := func(grace bool) device.Lease {
		t.Helper()
		connected = true
		l, err := x.Heartbeat(ctx, b)
		if err != nil || (l.GraceUntil > 0) != grace {
			t.Fatal("confirmation", err)
		}
		assertLocal(false)
		return l
	}
	unreachable := func(allowed bool) {
		t.Helper()
		connected = false
		if _, err := x.Heartbeat(ctx, b); !errors.Is(err, terminal.ErrTransport) {
			t.Fatal("outage must not claim a fresh seat", err)
		}
		if err := x.Authorize(ctx, b, control); !errors.Is(err, terminal.ErrTransport) {
			t.Fatal("remote control during outage", err)
		}
		assertLocal(allowed)
	}

	unreachable(false)
	h.seats(t, key.ID, 0)
	heartbeat(false)
	unreachable(false)
	x.SetOfflineGrace(true)
	unreachable(false)
	l := heartbeat(true)
	l.Local[0] = control
	if err := x.Authorize(ctx, b, control); err != nil {
		t.Fatal(err)
	}
	advance(time.Minute)
	unreachable(true)
	other := b
	other.BindingGeneration++
	if x.OfflineAllowed(other, edit) {
		t.Fatal("unrelated binding")
	}
	restarted, err := terminal.New(x.Identity(), x.device.key, link, h.bus.Now)
	if err != nil {
		t.Fatal(err)
	}
	restarted.SetOfflineGrace(true)
	if restarted.OfflineAllowed(b, edit) || !errors.Is(restarted.Renew(ctx), terminal.ErrSession) {
		t.Fatal("client restart kept local state")
	}
	connected = true
	if err := x.Renew(ctx); err != nil {
		t.Fatal(err)
	}
	unreachable(false)
	l = heartbeat(true)
	if l.GraceUntil != l.LicenseUntil {
		t.Fatal("unbounded commercial deadline")
	}
	advance(time.Minute)
	unreachable(true)
	advance(time.Minute - time.Millisecond)
	assertLocal(true)
	advance(time.Millisecond)
	assertLocal(false)
	h.seats(t, key.ID, 0)
	connected = true
	_, err = x.Heartbeat(ctx, b)
	expectRejection(t, err, device.BusinessDenied)
	h.alter(t, h.license(t, key.ID), "renew", 600)
	unreachable(false)
	h.seats(t, key.ID, 0)
	heartbeat(true)
	h.seats(t, key.ID, 1)
	advance(time.Minute)
	unreachable(true)
	h.alter(t, h.license(t, key.ID), "revoke", 0)
	h.seats(t, key.ID, 0)
	connected = true
	_, err = x.Heartbeat(ctx, b)
	expectRejection(t, err, device.BusinessDenied)
	unreachable(false)
}

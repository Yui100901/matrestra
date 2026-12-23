package host

import (
	"context"
	"crypto/ed25519"
	"errors"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/sdk/terminal"
)

// Run with -v. Every enrollment and signature is real. The temporary
// transport calls the same application entry point as a network adapter.
func TestIndependentDeviceDemo(t *testing.T) {
	h := deviceFixture(t)
	ctx := t.Context()
	_, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	local := func(ctx context.Context, packet []byte) (device.Response, error) {
		return h.device.Exchange(ctx, packet, nil)
	}
	now := func() time.Time { return h.now }
	client, err := terminal.New(terminal.Identity{KeyVersion: 1, Capability: h.node.Version}, private, local, now)
	if err != nil {
		t.Fatal(err)
	}
	admission := applyDevice(t, h.device, h.manager, invite(h.node, 0, client.PublicKey(), false))
	state, err := client.Enroll(ctx, device.Enrollment{Space: h.space, TypeID: h.node.TypeID, Code: admission.Code})
	if err != nil || state != "active" || client.Identity().ID != admission.Device.ID {
		t.Fatal("enrollment", err)
	}
	if h.currentDevice(t).Online {
		t.Fatal("enrollment implicitly connected")
	}
	t.Log("registered against the pinned node without products or licenses")
	if err := client.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	first := h.currentDevice(t)
	if !first.Online {
		t.Fatal("offline after connect")
	}
	h.now = h.now.Add(time.Minute)
	if err := client.Renew(ctx); err != nil || client.SessionDeadline() <= first.IdleUntil {
		t.Fatal("session renewal", err)
	}
	if err := client.Invoke(ctx, "action", struct{}{}, nil); !errors.Is(err, terminal.Rejection{Code: device.Unsupported}) {
		t.Fatal("unexpected control", err)
	}
	t.Log("connected, renewed, no control right granted")
	if err := client.Disconnect(ctx); err != nil || h.currentDevice(t).Online {
		t.Fatal("disconnect", err)
	}
	if err := client.Renew(ctx); !errors.Is(err, terminal.ErrSession) {
		t.Fatal("renewed disconnected session")
	}
	other, err := terminal.New(client.Identity(), private, local, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := other.Connect(ctx); err != nil || h.currentDevice(t).Generation <= first.Generation {
		t.Fatal("reconnect", err)
	}
	t.Log("disconnected and reauthenticated with a new generation")
	applyDevice(t, h.device, h.manager, deviceChange(h.node, h.currentDevice(t).Revision, "revoke"))
	if err := other.Renew(ctx); !errors.Is(err, terminal.Rejection{Code: device.Denied}) {
		t.Fatal("revoked session", err)
	}
	if err := other.Connect(ctx); !errors.Is(err, terminal.Rejection{Code: device.Denied}) {
		t.Fatal("revoked key", err)
	}
	t.Log("revocation invalidated both session and key")
}

func TestDeviceReceiptSurvivesRestart(t *testing.T) {
	h := deviceFixture(t)
	c := h.issue(t, false)
	c.enroll(t)
	active := c.connect(t)
	q := c.use(active, "renew")
	c.send(t, q, device.OK)
	h.reopen()
	h.s = newAccounts(t, h.lab)
	c.h = makeDeviceLab(t, h.roleLab, h.manager, h.node)
	c.send(t, q, device.Replayed)
	c.send(t, c.use(active, "renew"), device.OK)
}

//go:build license || complete

package host

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/https"
	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/sdk/terminal"
)

type wireSeat struct {
	*wireClient
	binding device.Binding
}

func (h *licenseLab) online(t *testing.T, send terminal.Transport, name string, key api.IssuedKey) wireSeat {
	t.Helper()
	x := h.inviteClient(t, send, name)
	x.login(t)
	result, err := x.Activate(t.Context(), x.claim(key.Key))
	if err != nil {
		t.Fatal(err)
	}
	return wireSeat{x, result.Binding(x.ref)}
}
func (x wireSeat) pulse(ctx context.Context, grace bool) (device.Lease, error) {
	var l device.Lease
	err := x.Invoke(ctx, "heartbeat", device.Heartbeat{Binding: x.binding, Grace: grace}, &l)
	return l, err
}
func (x wireSeat) check(ctx context.Context, key string, capability int64) error {
	in := device.Authorization{Binding: x.binding, Feature: device.Feature{Key: key, Capability: capability}}
	return x.Invoke(ctx, "authorize", in, &struct{}{})
}

func TestHTTPSHeartbeatCompetitionAndInvalidation(t *testing.T) {
	h := licenseFixture(t, https.Bundle)
	ctx := t.Context()
	advance := h.wireClock()
	send, _, _, _ := startChannel(t, h.roleLab)
	key := h.writeLicense(t, h.issueChange(1)).Keys[0]
	clients := []wireSeat{h.online(t, send, "首台", key), h.online(t, send, "次台", key), h.online(t, send, "末台", key)}
	h.seats(t, key.ID, 0)
	expectRejection(t, clients[0].check(ctx, "edit", 2), device.BusinessDenied)
	free := clients[0]
	free.binding.BindingID, free.binding.BindingGeneration = "", 0
	if err := free.check(ctx, "status", 1); err != nil {
		t.Fatal("unlicensed status", err)
	}
	expectRejection(t, free.check(ctx, "edit", 2), device.BusinessDenied)
	expectRejection(t, free.Invoke(ctx, "heartbeat", map[string]any{"entitlements": []string{"pro"}}, nil), device.Invalid)
	h.seats(t, key.ID, 0)

	var wg sync.WaitGroup
	var results [3]error
	start := make(chan struct{})
	for i, x := range clients {
		wg.Go(func() { <-start; _, results[i] = x.pulse(ctx, false) })
	}
	close(start)
	wg.Wait()
	var holders []wireSeat
	var waiting wireSeat
	for i, r := range results {
		if r == nil {
			holders = append(holders, clients[i])
			continue
		}
		expectRejection(t, r, device.SeatQuota)
		waiting = clients[i]
	}
	if len(holders) != 2 || waiting.wireClient == nil {
		t.Fatal("unexpected winners")
	}
	h.seats(t, key.ID, 2)
	if r, err := send(ctx, waiting.last); err != nil || r.Code != device.Replayed {
		t.Fatal("quota denial lost", err)
	}
	if v := waiting.device.h.currentDevice(t); !v.Online || v.LastDenial != string(device.SeatQuota) {
		t.Fatal("connection confused with seat")
	}
	for _, x := range holders {
		if err := x.check(ctx, "edit", 2); err != nil {
			t.Fatal("online entitlement", err)
		}
		expectRejection(t, x.check(ctx, "edit", 1), device.BusinessDenied)
		expectRejection(t, x.check(ctx, "control", 1), device.BusinessDenied)
	}
	advance(time.Minute)
	if err := holders[0].Renew(ctx); err != nil {
		t.Fatal(err)
	}
	if l, err := holders[1].pulse(ctx, true); err != nil || l.GraceUntil != 0 || len(l.Local) != 0 {
		t.Fatal("no product consent", err)
	}
	advance(time.Minute)
	h.seats(t, key.ID, 1)
	expectRejection(t, holders[0].check(ctx, "edit", 2), device.BusinessDenied)
	if _, err := waiting.pulse(ctx, false); err != nil {
		t.Fatal("new admission", err)
	}
	h.seats(t, key.ID, 2)

	manage, err := deviceService(ctx, h.runtime(), h.key)
	if err != nil {
		t.Fatal(err)
	}
	kick := func(action string) {
		d := waiting.device.h.currentDevice(t)
		applyDevice(t, manage, h.manager, deviceChange(d.Node, d.Revision, action))
	}
	kick("offline")
	h.seats(t, key.ID, 1)
	_, err = waiting.pulse(ctx, false)
	expectRejection(t, err, device.Denied)
	if _, err = waiting.pulse(ctx, false); !errors.Is(err, terminal.ErrSession) {
		t.Fatal("stale session survived")
	}
	if err = waiting.Connect(ctx); err != nil {
		t.Fatal("fresh proof", err)
	}
	h.seats(t, key.ID, 1)
	if _, err = waiting.pulse(ctx, false); err != nil {
		t.Fatal(err)
	}
	h.seats(t, key.ID, 2)
	kick("ban")
	h.seats(t, key.ID, 1)
	expectRejection(t, waiting.Connect(ctx), device.Denied)
}

func TestHTTPSHeartbeatFailureAndLocalProjection(t *testing.T) {
	h := licenseFixture(t, https.Bundle)
	ctx := t.Context()
	advance := h.wireClock()
	send, _, _, _ := startChannel(t, h.roleLab)
	h.productA = h.submit(t, h.productA, api.ProductChange{Action: "policy", Grace: true, Features: sampleFeatures()})
	issue := h.issueChange(1)
	issue.Terms.Entitlements = []string{"pro", "control"}
	key := h.writeLicense(t, issue).Keys[0]
	x := h.online(t, send, "本地", key)
	if err := x.check(ctx, "control", 1); err != nil {
		t.Fatal("binding-only online feature", err)
	}
	h.seats(t, key.ID, 0)
	h.fault(t, `CREATE TRIGGER reject_lease BEFORE INSERT ON license_leases BEGIN SELECT RAISE(ABORT,'injected'); END;`)
	_, err := x.pulse(ctx, true)
	expectRejection(t, err, device.Unavailable)
	h.seats(t, key.ID, 0)
	h.fault(t, "DROP TRIGGER reject_lease")
	if l, err := x.pulse(ctx, false); err != nil || l.GraceUntil != 0 || len(l.Local) != 0 {
		t.Fatal("no client consent", err)
	}
	first, err := x.pulse(ctx, true)
	if err != nil || first.Binding != x.binding || first.GraceUntil != first.ExpiresAt || first.ExpiresAt != h.now.Add(device.SeatLifetime).UnixMilli() ||
		!slices.Equal(first.Local, []device.Feature{{Key: "edit", Capability: 2}}) {
		t.Fatal("heartbeat projection", err)
	}
	advance(time.Minute)
	h.fault(t, `CREATE TRIGGER reject_renew BEFORE UPDATE ON license_leases BEGIN SELECT RAISE(ABORT,'injected'); END;`)
	_, err = x.pulse(ctx, true)
	expectRejection(t, err, device.Unavailable)
	h.fault(t, "DROP TRIGGER reject_renew")
	if got := h.seats(t, key.ID, 1).Bindings[0].SeatUntil; got != first.ExpiresAt {
		t.Fatal("advanced on storage failure")
	}
	invalid := x
	invalid.binding.BindingGeneration++
	_, err = invalid.pulse(ctx, true)
	expectRejection(t, err, device.BusinessDenied)
	h.alter(t, h.license(t, key.ID), "revoke", 0)
	h.seats(t, key.ID, 0)
	expectRejection(t, x.check(ctx, "control", 1), device.BusinessDenied)
	_, err = x.pulse(ctx, true)
	expectRejection(t, err, device.BusinessDenied)
}

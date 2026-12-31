//go:build license || complete

package host

import (
	"bytes"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/https"
	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/sdk/terminal"
)

func TestHTTPSSubscriptionEntitlementsWithoutNewSeat(t *testing.T) {
	h := licenseFixture(t, https.Bundle)
	_, editor, _ := h.operator(t, "editor", "licenses.read", "licenses.entitlements")
	advance := h.wireClock()
	ctx := t.Context()
	send, _, _, _ := startChannel(t, h.roleLab)
	key := h.writeLicense(t, h.issueChange(1)).Keys[0]
	client := h.online(t, send, "权益调整", key)
	lease, err := client.Heartbeat(ctx, client.binding)
	if err != nil || client.check(ctx, "edit", 2) != nil {
		t.Fatal("initial edit", err)
	}
	expectRejection(t, client.check(ctx, "control", 1), device.BusinessDenied)
	advance(time.Second)
	before := h.seats(t, key.ID, 1)
	change := changeLicense(before.License, "entitlements", 0)
	change.Entitlements = []string{"control"}
	preview, err := h.licensing.Preview(editor, change)
	if err != nil || !slices.Equal(preview.Occupied, preview.Affected) || len(preview.Occupied) != 1 ||
		len(preview.Displaced) != 0 || preview.ProductRevision == 0 {
		t.Fatal("wrong impact", err)
	}
	if _, err := h.licensing.Apply(editor, h.command(t, editor, change)); err != nil {
		t.Fatal(err)
	}
	// New online decisions use the current terms immediately. The same
	// binding and continuous seat remain valid, without another heartbeat.
	expectRejection(t, client.check(ctx, "edit", 2), device.BusinessDenied)
	if err := client.check(ctx, "control", 1); err != nil {
		t.Fatal("missing new entitlement", err)
	}
	sub, err := client.Subscription(ctx, client.ref)
	if err != nil || !slices.Equal(sub.Entitlements, []string{"control"}) || sub.Binding != client.binding ||
		sub.SeatUntil != lease.ExpiresAt || sub.ExpiresAt != before.License.ExpiresAt {
		t.Fatal("subscription changed seat or deadline", err)
	}
	after := h.seats(t, key.ID, 1)
	if after.Bindings[0].SeatSince != before.Bindings[0].SeatSince || after.License.ActivatedAt != before.License.ActivatedAt {
		t.Fatal("lost original activation or seat")
	}
}

func TestHTTPSSubscriptionFollowsBindingWithoutTakingSeat(t *testing.T) {
	h := licenseFixture(t, https.Bundle)
	advance := h.wireClock()
	ctx := t.Context()
	send, _, _, _ := startChannel(t, h.roleLab)
	issue := h.issueChange(1)
	issue.Terms.DurationSeconds = 30 * 86400
	key := h.writeLicense(t, issue).Keys[0]
	advance(35 * time.Second)
	start := h.now.UnixMilli()
	a := h.online(t, send, "一号", key)
	advance(time.Second)
	b := h.online(t, send, "二号", key)
	c := h.online(t, send, "三号", key)
	initial := h.seats(t, key.ID, 0).License
	read := func(x wireSeat, seats int, until int64) device.Subscription {
		t.Helper()
		v, err := x.Subscription(ctx, x.ref)
		if err != nil || v.Binding != x.binding || v.State != "active" || v.AsOf != h.now.UnixMilli() ||
			v.ActivatedAt != start || v.ExpiresAt != start+30*86400000 || v.SeatUntil != until ||
			v.SeatLimit != seats || v.BindingLimit != 3 || !slices.Equal(v.Entitlements, []string{"pro"}) {
			t.Fatal("wrong subscription projection", err)
		}
		for _, secret := range []string{key.ID, key.Key, `"hint":`, x.device.invite.Code} {
			if secret == "" || bytes.Contains(x.reply.Body, []byte(secret)) {
				t.Fatal("private material in subscription")
			}
		}
		return v
	}
	read(a, 2, 0)
	if r, err := send(ctx, a.last); err != nil || r.Code != device.Replayed {
		t.Fatal("read receipt replay", err)
	}
	expectRejection(t, a.check(ctx, "edit", 2), device.BusinessDenied)
	h.seats(t, key.ID, 0)
	first, err := a.Heartbeat(ctx, a.binding)
	if err != nil {
		t.Fatal(err)
	}
	advance(2 * time.Second)
	second, err := b.Heartbeat(ctx, b.binding)
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Heartbeat(ctx, c.binding)
	expectRejection(t, err, device.SeatQuota)
	advance(10 * time.Second)
	read(a, 2, first.ExpiresAt)
	read(b, 2, second.ExpiresAt)
	read(c, 2, 0)
	if r := h.seats(t, key.ID, 2).License.Revision; r != initial.Revision {
		t.Fatal("subscription read changed the license")
	}
	change := func(seats int) {
		t.Helper()
		lower := changeLicense(h.license(t, key.ID), "limits", 0)
		lower.Limits = &api.LicenseLimits{BindingLimit: 3, SeatLimit: seats}
		h.writeLicense(t, lower)
	}
	change(1)
	read(a, 1, first.ExpiresAt)
	read(b, 1, 0)
	expectRejection(t, b.check(ctx, "edit", 2), device.BusinessDenied)
	h.seats(t, key.ID, 1)
	change(2)
	read(b, 2, 0)
	if _, err := b.Heartbeat(ctx, b.binding); err != nil {
		t.Fatal(err)
	}
	h.seats(t, key.ID, 2)
	change(0)
	read(c, 0, 0)
	h.seats(t, key.ID, 2)
	advance(time.UnixMilli(first.ExpiresAt).Sub(h.now))
	read(a, 0, 0)
	h.seats(t, key.ID, 1)
}

func TestHTTPSSubscriptionRejectsForeignClaimsAndEndsWithBinding(t *testing.T) {
	h := licenseFixture(t, https.Bundle)
	advance := h.wireClock()
	send, _, _, _ := startChannel(t, h.roleLab)
	ctx := t.Context()
	issue := h.issueChange(1)
	issue.Terms.DurationSeconds = 60
	key := h.writeLicense(t, issue).Keys[0]
	a := h.online(t, send, "已绑定", key)
	b := h.inviteClient(t, send, "未绑定")
	b.login(t)
	denied := func(x *wireClient, ref device.SoftwareRef) {
		t.Helper()
		_, err := x.Subscription(ctx, ref)
		expectRejection(t, err, device.BusinessDenied)
		if len(x.reply.Body) != 0 {
			t.Fatal("denial exposed details")
		}
	}
	denied(b, b.ref)
	denied(b, a.ref)
	denied(a.wireClient, device.SoftwareRef{InstallationID: a.ref.InstallationID, ReleaseID: "retired"})
	expectRejection(t, a.Invoke(ctx, "subscription", a.binding, nil), device.Invalid)
	expectRejection(t, a.Invoke(ctx, "subscription", a.claim(key.Key), nil), device.Invalid)
	expectRejection(t, a.Invoke(ctx, "subscription", device.SoftwareRef{}, nil), device.Invalid)
	if _, err := a.Heartbeat(ctx, a.binding); err != nil {
		t.Fatal(err)
	}
	advance(time.Minute)
	expired, err := a.Subscription(ctx, a.ref)
	if err != nil || expired.State != "expired" || expired.ExpiresAt != expired.AsOf || expired.SeatUntil != 0 {
		t.Fatal("expiry boundary", err)
	}
	h.seats(t, key.ID, 0)
	advance(3 * time.Second)
	v := h.alter(t, h.license(t, key.ID), "renew", 120)
	renewed, err := a.Subscription(ctx, a.ref)
	if err != nil || renewed.ActivatedAt != expired.ActivatedAt || renewed.State != "active" ||
		renewed.ExpiresAt != h.now.Add(2*time.Minute).UnixMilli() || renewed.SeatUntil != 0 {
		t.Fatal("renewal after expiry", err)
	}
	v = h.alter(t, v, "shorten", 45)
	if short, err := a.Subscription(ctx, a.ref); err != nil || short.ExpiresAt != renewed.ExpiresAt-45000 {
		t.Fatal("shortening", err)
	}
	if err := a.Disconnect(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Subscription(ctx, a.ref); !errors.Is(err, terminal.ErrSession) {
		t.Fatal("read while signed out")
	}
	if err := a.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	if current, err := a.Subscription(ctx, a.ref); err != nil || current.Binding != a.binding || current.SeatUntil != 0 {
		t.Fatal("read after fresh proof", err)
	}
	move := changeLicense(v, "transfer", 0)
	move.BindingID, move.Destination = a.binding.BindingID, b.ref.InstallationID
	h.writeLicense(t, move)
	denied(a.wireClient, a.ref)
	if moved, err := b.Subscription(ctx, b.ref); err != nil || moved.BindingID == a.binding.BindingID || moved.ExpiresAt != v.ExpiresAt {
		t.Fatal("read after transfer", err)
	}
	h.alter(t, h.license(t, key.ID), "revoke", 0)
	denied(b, b.ref)
}

package terminal

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/protocol/device"
)

func TestSubscriptionRejectsStaleForeignOrIncompleteTerms(t *testing.T) {
	stamp := time.Now()
	x := newLink(t, func() time.Time { return stamp })
	now := stamp.UnixMilli()
	sample := device.Subscription{
		Binding: x.b, State: "active", ActivatedAt: now - 1000, AsOf: now, ExpiresAt: now + 60000,
		SeatLimit: 2, BindingLimit: 3, SeatUntil: now + 30000, Entitlements: []string{"pro"},
	}
	var body []byte
	x.send = func(ctx context.Context, _ []byte) (device.Response, error) {
		q, ok := Outbound(ctx)
		var input device.SoftwareRef
		if !ok || q.Operation != "subscription" || device.Decode(q.Body, &input) != nil || input != x.b.SoftwareRef {
			t.Fatal("read must send only the software reference")
		}
		r := device.Reply(stamp, q, device.OK)
		r.DeviceID, r.State, r.Session, r.KeyVersion, r.Generation = x.identity.ID, "active", q.Session, q.KeyVersion, q.Generation
		r.IdleUntil, r.Body = stamp.Add(device.SessionIdle).UnixMilli(), body
		return r, nil
	}
	encode := func(v device.Subscription) { body, _ = json.Marshal(v) }
	query := func() error {
		_, err := x.Subscription(t.Context(), x.b.SoftwareRef)
		return err
	}
	encode(sample)
	if err := query(); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*device.Subscription){
		"installation":  func(v *device.Subscription) { v.InstallationID = "other" },
		"release":       func(v *device.Subscription) { v.ReleaseID = "other" },
		"binding":       func(v *device.Subscription) { v.BindingID = "" },
		"generation":    func(v *device.Subscription) { v.BindingGeneration = 0 },
		"clock":         func(v *device.Subscription) { v.AsOf = now - 6000; v.ActivatedAt = now - 6001 },
		"future":        func(v *device.Subscription) { v.AsOf = now + 61000; v.ExpiresAt = now + 62000; v.SeatUntil = 0 },
		"start":         func(v *device.Subscription) { v.ActivatedAt = now + 1 },
		"expiry":        func(v *device.Subscription) { v.ExpiresAt = now; v.SeatUntil = 0 },
		"state":         func(v *device.Subscription) { v.State = "expired" },
		"terms":         func(v *device.Subscription) { v.Entitlements = []string{"pro", "pro"} },
		"invalid label": func(v *device.Subscription) { v.Entitlements = []string{"  "} },
		"limit":         func(v *device.Subscription) { v.SeatLimit = -1 },
		"seat":          func(v *device.Subscription) { v.SeatUntil = v.ExpiresAt + 1 },
		"too long":      func(v *device.Subscription) { v.ExpiresAt = now + 180000; v.SeatUntil = now + 120001 },
		"expired seat":  func(v *device.Subscription) { v.ExpiresAt = now; v.State = "expired" },
	} {
		v := sample
		change(&v)
		encode(v)
		if !errors.Is(query(), device.ErrInvalid) {
			t.Fatalf("%s accepted", name)
		}
	}
	for _, field := range []string{"seatLimit", "bindingLimit", "seatUntil"} {
		encode(sample)
		var fields map[string]any
		if err := json.Unmarshal(body, &fields); err != nil {
			t.Fatal(err)
		}
		delete(fields, field)
		body, _ = json.Marshal(fields)
		if !errors.Is(query(), device.ErrInvalid) {
			t.Fatalf("missing %s", field)
		}
	}
	sample.SeatUntil, sample.SeatLimit, sample.BindingLimit = 0, 0, 0
	encode(sample)
	if err := query(); err != nil {
		t.Fatal("explicit zero limits", err)
	}
}

func TestSubscriptionReadCannotCreateOrExtendGrace(t *testing.T) {
	stamp := time.Now()
	x := newLink(t, func() time.Time { return stamp })
	x.confirm(t)
	link := x.send
	detached := false
	seatUntil := stamp.Add(device.SeatLifetime).UnixMilli()
	x.send = func(ctx context.Context, packet []byte) (device.Response, error) {
		q, _ := Outbound(ctx)
		if q.Operation != "subscription" {
			return link(ctx, packet)
		}
		if detached {
			return device.Response{}, ErrTransport
		}
		now := stamp.UnixMilli()
		r := device.Reply(stamp, q, device.OK)
		r.DeviceID, r.State, r.Session, r.KeyVersion, r.Generation = x.identity.ID, "active", q.Session, q.KeyVersion, q.Generation
		r.IdleUntil = stamp.Add(device.SessionIdle).UnixMilli()
		r.Body, _ = json.Marshal(device.Subscription{Binding: x.b, State: "active", AsOf: now, ActivatedAt: now - 1000,
			ExpiresAt: now + 600000, SeatUntil: seatUntil, Entitlements: []string{"pro"}})
		return r, nil
	}
	if _, err := x.Subscription(t.Context(), x.b.SoftwareRef); err != nil {
		t.Fatal(err)
	}
	detached = true
	if _, err := x.Subscription(t.Context(), x.b.SoftwareRef); !errors.Is(err, ErrTransport) || !x.OfflineAllowed(x.b, localEdit) {
		t.Fatal("unchanged seat lost existing grace")
	}

	detached, seatUntil = false, 0
	x.confirm(t)
	if _, err := x.Subscription(t.Context(), x.b.SoftwareRef); err != nil {
		t.Fatal(err)
	}
	detached = true
	if _, err := x.Subscription(t.Context(), x.b.SoftwareRef); !errors.Is(err, ErrTransport) || x.OfflineAllowed(x.b, localEdit) {
		t.Fatal("lost seat retained grace")
	}

	detached = false
	x.confirm(t)
	var snapshot device.Subscription
	if err := x.Invoke(t.Context(), "subscription", x.b.SoftwareRef, &snapshot); err != nil || snapshot.Binding != x.b || snapshot.SeatUntil != 0 {
		t.Fatal("generic subscription after seat loss", err)
	}
	x.disconnect(t, false)
}

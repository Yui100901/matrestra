package terminal

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Yui100901/matrestra/protocol/device"
)

var localEdit = device.Feature{Key: "edit", Capability: 2}

type testLink struct {
	*Client
	b        device.Binding
	script   func(int32) (time.Duration, device.Code)
	attempts atomic.Int32
	delay    time.Duration
	err      error
	code     device.Code
	mutate   func(*device.Lease)
}

func newLink(t *testing.T, now func() time.Time) *testLink {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	x := &testLink{b: device.Binding{SoftwareRef: device.SoftwareRef{InstallationID: rand.Text(), ReleaseID: rand.Text()}, BindingID: rand.Text(), BindingGeneration: 1}}
	id := Identity{ID: rand.Text(), Capability: 1, KeyVersion: 1}
	send := func(ctx context.Context, packet []byte) (device.Response, error) {
		n := x.attempts.Add(1)
		if x.script != nil {
			x.delay, x.code = x.script(n)
		}
		msg, err := device.Parse(packet)
		if err != nil {
			return device.Response{}, err
		}
		q, err := msg.Verify(pub)
		if err != nil || q.Operation != "heartbeat" || q.Check(now()) != device.OK {
			return device.Response{}, device.ErrInvalid
		}
		var in device.Heartbeat
		if device.Decode(q.Body, &in) != nil || in.Binding != x.b {
			return device.Response{}, device.ErrInvalid
		}
		if x.delay != 0 {
			select {
			case <-time.After(x.delay):
			case <-ctx.Done():
				return device.Response{}, ctx.Err()
			}
		}
		if x.err != nil {
			return device.Response{}, x.err
		}
		if x.code != "" {
			return device.Reply(now(), q, x.code), nil
		}
		stamp := now()
		r := device.Reply(stamp, q, device.OK)
		r.DeviceID, r.State, r.Session, r.KeyVersion, r.Generation = id.ID, "active", q.Session, q.KeyVersion, q.Generation
		r.IdleUntil = stamp.Add(device.SessionIdle).UnixMilli()
		l := device.Lease{Binding: x.b, StartedAt: r.ServerTime, RefreshedAt: r.ServerTime,
			ExpiresAt: stamp.Add(device.SeatLifetime).UnixMilli(), LicenseUntil: stamp.Add(time.Hour).UnixMilli(), Local: []device.Feature{}}
		if in.Grace {
			l.GraceUntil = l.ExpiresAt
			l.Local = append(l.Local, localEdit)
		}
		if x.mutate != nil {
			x.mutate(&l)
		}
		r.Body, err = json.Marshal(l)
		return r, err
	}
	x.Client, err = New(id, key, send, now)
	if err != nil {
		t.Fatal(err)
	}
	x.session, x.generation, x.idleUntil = rand.Text(), 2, now().Add(device.SessionIdle).UnixMilli()
	x.SetOfflineGrace(true)
	return x
}

func (x *testLink) confirm(t *testing.T) {
	t.Helper()
	if l, err := x.Heartbeat(t.Context(), x.b); err != nil || l.GraceUntil == 0 || x.OfflineAllowed(x.b, localEdit) {
		t.Fatal("online heartbeat", err)
	}
}

func (x *testLink) disconnect(t *testing.T, allowed bool) {
	t.Helper()
	x.err = ErrTransport
	if _, err := x.Heartbeat(t.Context(), x.b); !errors.Is(err, ErrTransport) || x.OfflineAllowed(x.b, localEdit) != allowed {
		t.Fatal("offline decision", err)
	}
}

func TestHeartbeatScheduleAndTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		x := newLink(t, time.Now)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		x.script = func(n int32) (time.Duration, device.Code) {
			switch n {
			case 2:
				return time.Minute, ""
			case 4:
				return 0, device.SeatQuota
			}
			return 0, ""
		}
		done := make(chan error, 1)
		go func() { done <- x.RunHeartbeat(ctx, x.b) }()
		synctest.Wait()
		if x.attempts.Load() != 1 {
			t.Fatal("missing first heartbeat")
		}
		time.Sleep(time.Minute - time.Millisecond)
		synctest.Wait()
		if x.attempts.Load() != 1 {
			t.Fatal("early tick")
		}
		time.Sleep(time.Millisecond + device.RequestTimeout)
		synctest.Wait()
		if x.attempts.Load() != 2 || !x.OfflineAllowed(x.b, localEdit) {
			t.Fatal("timeout or grace")
		}
		time.Sleep(time.Minute - device.RequestTimeout)
		synctest.Wait()
		if x.attempts.Load() != 3 || x.OfflineAllowed(x.b, localEdit) {
			t.Fatal("no online recovery")
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		if err := <-done; !errors.Is(err, Rejection{device.SeatQuota}) || x.attempts.Load() != 4 {
			t.Fatal("retried rejection", err)
		}
		x.disconnect(t, false)
	})
}

func TestLeaseTimeAndCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		x := newLink(t, time.Now)
		x.delay = 5 * time.Second
		x.confirm(t)
		x.delay = 0
		x.disconnect(t, true)
		time.Sleep(115*time.Second - time.Millisecond)
		if !x.OfflineAllowed(x.b, localEdit) {
			t.Fatal("lost before cutoff")
		}
		time.Sleep(time.Millisecond)
		if x.OfflineAllowed(x.b, localEdit) {
			t.Fatal("latency extended 120 seconds")
		}

		x = newLink(t, time.Now)
		x.confirm(t)
		x.delay = time.Minute
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if _, err := x.Heartbeat(ctx, x.b); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
		x.delay = 0
		x.disconnect(t, false)
	})
	now := time.Now()
	x := newLink(t, func() time.Time { return now })
	x.confirm(t)
	now = now.Add(time.Second)
	x.disconnect(t, true)
	now = now.Add(-time.Millisecond)
	if x.OfflineAllowed(x.b, localEdit) {
		t.Fatal("clock rollback")
	}
	now = now.Add(time.Second)
	x.disconnect(t, false)
}

func TestInvalidLeaseNeverEnablesGrace(t *testing.T) {
	for name, change := range map[string]func(*device.Lease){
		"binding":    func(l *device.Lease) { l.BindingGeneration++ },
		"version":    func(l *device.Lease) { l.ReleaseID = rand.Text() },
		"order":      func(l *device.Lease) { l.StartedAt++ },
		"future":     func(l *device.Lease) { l.RefreshedAt += 61000 },
		"duration":   func(l *device.Lease) { l.ExpiresAt++ },
		"license":    func(l *device.Lease) { l.LicenseUntil = l.ExpiresAt - 1 },
		"limit":      func(l *device.Lease) { l.GraceUntil++ },
		"disabled":   func(l *device.Lease) { l.GraceUntil = 0 },
		"duplicate":  func(l *device.Lease) { l.Local = append(l.Local, localEdit) },
		"empty":      func(l *device.Lease) { l.Local = nil },
		"feature":    func(l *device.Lease) { l.Local[0].Key = "*" },
		"capability": func(l *device.Lease) { l.Local[0].Capability = 0 },
	} {
		t.Run(name, func(t *testing.T) {
			x := newLink(t, time.Now)
			x.confirm(t)
			x.mutate = change
			if _, err := x.Heartbeat(t.Context(), x.b); !errors.Is(err, device.ErrInvalid) {
				t.Fatal(err)
			}
			x.disconnect(t, false)
		})
	}
}

func TestLocalWindowInvalidation(t *testing.T) {
	for _, code := range []device.Code{device.BusinessDenied, device.SeatQuota, device.Unavailable, device.Replayed, device.Expired, device.Invalid} {
		x := newLink(t, time.Now)
		x.confirm(t)
		x.code = code
		if _, err := x.Heartbeat(t.Context(), x.b); !errors.Is(err, Rejection{code}) {
			t.Fatal(err)
		}
		x.disconnect(t, false)
	}
	x := newLink(t, time.Now)
	x.confirm(t)
	x.disconnect(t, true)
	x.SetOfflineGrace(false)
	x.SetOfflineGrace(true)
	x.disconnect(t, false)
	x = newLink(t, time.Now)
	x.confirm(t)
	x.err = device.ErrInvalid
	if _, err := x.Heartbeat(t.Context(), x.b); !errors.Is(err, device.ErrInvalid) {
		t.Fatal(err)
	}
	x.disconnect(t, false)
	x = newLink(t, time.Now)
	x.confirm(t)
	x.idleUntil = time.Now().UnixMilli()
	if x.OfflineAllowed(x.b, localEdit) {
		t.Fatal("expired session")
	}
	if _, err := x.Heartbeat(t.Context(), x.b); !errors.Is(err, ErrSession) {
		t.Fatal(err)
	}
}

func TestConcurrentHeartbeatAndRead(t *testing.T) {
	x := newLink(t, time.Now)
	var wg sync.WaitGroup
	for i := range 10 {
		wg.Go(func() {
			x.SetOfflineGrace(i%2 == 0)
			if _, err := x.Heartbeat(t.Context(), x.b); err != nil {
				t.Error(err)
			}
			if x.OfflineAllowed(x.b, localEdit) {
				t.Error("online")
			}
		})
	}
	wg.Wait()
}

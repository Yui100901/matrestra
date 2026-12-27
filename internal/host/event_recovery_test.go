//go:build iot || rooms || sensors || complete

package host

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/events"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestEventRecovery(t *testing.T) {
	h := sensorFixture(t, events.Bundle)
	s := eventService(h.runtime())
	owner := watch(t, h, s)
	_, listener, binding := h.operator(t, "recover", "telemetry.read", "events.read", "events.subscribe")
	_, other, _ := h.operator(t, "separate", "telemetry.read", "events.read", "events.subscribe")
	listen := api.Follow{NodeID: h.node.ID, NodeRevision: h.node.Revision, Field: "property.temperature", Enabled: true}
	if _, err := s.Follow(listener, listen); err != nil {
		t.Fatal(err)
	}
	// Explicit off, both before and after a stop, is not a recovery request.
	manual := api.Window{NodeID: h.node.ID, NodeRevision: h.node.Revision, Key: "brightness", Above: 35, Below: 30, Seconds: 60}
	if _, err := s.Configure(owner, manual); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Follow(listener, api.Follow{NodeID: h.node.ID, NodeRevision: h.node.Revision, Field: "property.brightness"}); err != nil {
		t.Fatal(err)
	}
	list := func(actor context.Context, count int) []api.StoppedEvent {
		t.Helper()
		v, err := s.Recovery(actor, api.EventRecoveryQuery{})
		if err != nil || len(v.Items) != count || v.More {
			t.Fatal("pending", v, err)
		}
		return v.Items
	}
	worker := eventWorker(t, h, s)
	feed := func(want int) {
		t.Helper()
		worker.Cycle(t.Context())
		worker.Cycle(t.Context())
		mine, err := s.Feed(listener, api.FeedQuery{All: true, Mine: true})
		if err != nil || len(mine.Items) != want {
			t.Fatal("personal events", mine, err)
		}
	}
	list(owner, 0)
	list(listener, 0)
	h.report(t, h.value("temperature", "31", 1), "current")
	h.advance(time.Minute)
	feed(1)
	h.activate(t, "events", false)
	if v, err := s.Recovery(owner, api.EventRecoveryQuery{}); err == nil || len(v.Items) != 0 {
		t.Fatal("disabled", v, err)
	}
	h.activate(t, "events", true)
	list(h.admin, 0)
	list(other, 0)
	a, b := list(owner, 1)[0], list(listener, 1)[0]
	if a.Window == nil || a.Window.Enabled || a.Window.Revision != 2 || a.Window.Key != "temperature" || a.Follow != nil || b.Window != nil || b.Follow == nil || b.Follow.Field != listen.Field || b.Follow.Enabled || b.Follow.Revision != 2 {
		t.Fatal(a, b)
	}
	p := *a.Window
	p.Enabled = true
	if _, err := s.Configure(owner, p); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Configure(owner, p); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale recovery", err)
	}
	list(owner, 0)
	list(listener, 1)
	feed(1)
	h.report(t, h.value("temperature", "33", 2), "current")
	h.advance(time.Minute)
	// One cycle fires the deadline after the delivery pass. The resulting
	// event exists but has not yet reached the subscription consumer.
	worker.Cycle(t.Context())
	before, err := s.Feed(owner, api.FeedQuery{NodeID: h.node.ID, Field: listen.Field})
	if err != nil || len(before.Items) != 2 {
		t.Fatal("expected two recorded events before renewal", len(before.Items), err)
	}
	f := *b.Follow
	f.Enabled = true
	if _, err := s.Follow(listener, f); err != nil {
		t.Fatal(err)
	}
	list(listener, 0)
	feed(1)
	h.report(t, h.value("temperature", "26", 3), "current")
	feed(2)
	h.activate(t, "events", false)
	h.activate(t, "events", true)
	h.stop()
	h.reopen()
	h.s = newAccounts(t, h.lab)
	s = eventService(h.runtime())
	p = *list(owner, 1)[0].Window
	stale := p
	stale.NodeRevision++
	stale.Enabled = true
	if _, err := s.Configure(owner, stale); !errors.Is(err, access.ErrConflict) {
		t.Fatal("mismatched device revision", err)
	}
	list(owner, 1)
	if _, err := s.Configure(owner, p); err != nil {
		t.Fatal(err)
	}
	list(owner, 0)
	f = *list(listener, 1)[0].Follow
	if err := h.s.Withdraw(h.admin, withdraw(binding)); err != nil {
		t.Fatal(err)
	}
	list(listener, 0)
	f.Enabled = true
	if _, err := s.Follow(listener, f); !errors.Is(err, access.ErrDenied) {
		t.Fatal("revoked actor", err)
	}
}

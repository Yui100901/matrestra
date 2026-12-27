//go:build iot || rooms || sensors || complete

package host

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/events"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestHTTPSSubscriptionInventory(t *testing.T) {
	h := sensorFixture(t, events.Bundle)
	s := eventService(h.runtime())
	member, me, binding := h.operator(t, "mine", "events.read", "events.subscribe", "telemetry.read", "telemetry.events")
	_, peer, _ := h.operator(t, "peer", "events.read", "events.subscribe", "telemetry.read")
	_, denied, _ := h.operator(t, "no-read", "events.read", "events.subscribe")
	list := api.SubscriptionQuery{}
	if p, err := s.MySubscriptions(denied, list); !errors.Is(err, access.ErrDenied) || p.Items != nil {
		t.Fatal("no telemetry scope", p, err)
	}
	for _, bad := range []api.SubscriptionQuery{{Offset: -1}, {Keyword: strings.Repeat("测", 101)}} {
		if _, err := s.MySubscriptions(me, bad); !errors.Is(err, access.ErrInvalid) {
			t.Fatal(err)
		}
	}
	property := api.Follow{NodeID: h.node.ID, NodeRevision: h.node.Revision, Field: "property.temperature", Enabled: true}
	if _, err := s.Follow(peer, property); err != nil {
		t.Fatal(err)
	}
	if p, err := s.MySubscriptions(me, list); err != nil || p.Active != 0 || len(p.Items) != 0 {
		t.Fatal("peer leaked", p, err)
	}
	first, err := s.Follow(me, property)
	if err != nil {
		t.Fatal(err)
	}
	if p, err := s.MySubscriptions(me, list); err != nil || p.Active != 1 || p.Pending != 0 || len(p.Items) != 1 || p.Items[0].Follow != first || p.Items[0].Name != h.node.Name {
		t.Fatal("without window", p, err)
	}
	history := api.FeedQuery{All: true, Mine: true, AlertsOnly: true}
	if p, err := s.Feed(me, history); err != nil || len(p.Items) != 0 || p.OtherEvents {
		t.Fatal("without events", p, err)
	}
	event := property
	event.Field = "event.alert"
	current, err := s.Follow(me, event)
	if err != nil {
		t.Fatal(err)
	}
	if p, err := s.MySubscriptions(me, api.SubscriptionQuery{Keyword: "  ALERT "}); err != nil || p.Active != 2 || p.Matched != 1 || len(p.Items) != 1 || p.Items[0].Follow != current {
		t.Fatal("two fields", p, err)
	}
	if p, err := s.MySubscriptions(me, api.SubscriptionQuery{Keyword: "unknown"}); err != nil || p.Active != 2 || p.Matched != 0 || len(p.Items) != 0 {
		t.Fatal("no matches", p, err)
	}
	worker := eventWorker(t, h, s)
	report := func(seq int64) {
		t.Helper()
		h.advance(time.Second)
		if _, err := h.client.ReportEvent(t.Context(), h.value("alert", `{"hot":true}`, seq)); err != nil {
			t.Fatal(err)
		}
		worker.Cycle(t.Context())
	}
	report(1)
	if p, err := s.Feed(me, history); err != nil || len(p.Items) != 0 || !p.OtherEvents || p.Next != 0 {
		t.Fatal("filtered", p, err)
	}
	history.AlertsOnly = false
	first.Enabled = false
	if _, err := s.Follow(me, first); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Follow(me, first); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale unsubscribe", err)
	}
	if p, err := s.MySubscriptions(me, list); err != nil || p.Active != 1 || p.Matched != 1 || p.Items[0].Follow != current {
		t.Fatal("wrong field", p, err)
	}
	if p, err := s.MySubscriptions(peer, list); err != nil || p.Active != 1 || p.Items[0].Follow.Field != property.Field {
		t.Fatal("other member", p, err)
	}

	// Exercise the real disable hooks. A manual cancellation must stay hidden.
	if err := h.db.Write(t.Context(), events.Bundle.OnDisable); err != nil {
		t.Fatal(err)
	}
	if err := h.db.Write(t.Context(), events.Bundle.BeforeResume); err != nil {
		t.Fatal(err)
	}
	paused, err := s.MySubscriptions(me, list)
	if err != nil || paused.Active != 0 || paused.Pending != 1 || len(paused.Items) != 1 || paused.Items[0].State != "paused" || paused.Items[0].Follow.Enabled || paused.Items[0].Follow.Revision != current.Revision+1 {
		t.Fatal("paused", paused, err)
	}
	report(2)
	resume := paused.Items[0].Follow
	resume.Enabled = true
	if _, err := s.Follow(me, resume); err != nil {
		t.Fatal(err)
	}
	report(3)
	if p, err := s.Feed(me, history); err != nil || len(p.Items) != 2 || p.Items[0].ValueJSON != "" {
		t.Fatal("history or backfill", p, err)
	}
	if err := h.s.Withdraw(h.admin, withdraw(binding)); err != nil {
		t.Fatal(err)
	}
	if p, err := s.MySubscriptions(me, list); !errors.Is(err, access.ErrDenied) || p.Active != 0 || p.Items != nil {
		t.Fatal("revoked", p, err)
	}
	role := h.create(t, "read-events", "events.read", "events.subscribe", "telemetry.events")
	h.bind(t, member, role, domain.Whole)
	stale, err := s.MySubscriptions(me, list)
	if err != nil || stale.Active != 0 || stale.Pending != 1 || stale.Items[0].State != "changed" || stale.Items[0].Follow.Enabled {
		t.Fatal("silently resumed", stale, err)
	}
	cancel := stale.Items[0].Follow
	if _, err := s.Follow(me, cancel); err != nil {
		t.Fatal(err)
	}
	if p, err := s.MySubscriptions(me, list); err != nil || p.Active+p.Pending != 0 || p.Matched != 0 {
		t.Fatal("manual cancellation", p, err)
	}
	if p, err := s.Feed(me, history); err != nil || len(p.Items) != 2 {
		t.Fatal("lost history", p, err)
	}
}

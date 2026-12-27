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
	if err != nil || paused.Active != 0 || paused.Pending != 1 || len(paused.Items) != 1 || paused.Items[0].State != "paused" || paused.Items[0].PreviousNodeRevision != 0 || paused.Items[0].Follow.Enabled || paused.Items[0].Follow.Revision != current.Revision+1 {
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
	if err != nil || stale.Active != 0 || stale.Pending != 1 || stale.Items[0].State != "changed" || stale.Items[0].PreviousNodeRevision != 0 || stale.Items[0].Follow.Enabled {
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

func TestSubscriptionDeviceRevisionChange(t *testing.T) {
	h := sensorFixture(t, events.Bundle)
	s := eventService(h.runtime())
	_, me, _ := h.operator(t, "subscriber", "events.read", "events.subscribe", "telemetry.read")
	f, err := s.Follow(me, api.Follow{NodeID: h.node.ID, NodeRevision: h.node.Revision, Field: "property.temperature", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	h.activate(t, "events", false)
	nodes := nodeService(h.roleLab)
	current, err := nodes.Detail(h.manager, api.NodeRef{ID: h.node.ID})
	if err != nil {
		t.Fatal(err)
	}
	change := api.NodeChange{
		Action: "update", ID: h.node.ID, Revision: h.node.Revision, TypeID: h.node.TypeID, Version: h.node.Version,
		Name: h.node.Name + "新", Endpoints: current.Endpoints,
	}
	review, err := nodes.Review(h.manager, api.NodeReview{Change: change})
	if err != nil {
		t.Fatal(err)
	}
	n, err := nodes.Save(h.manager, api.SaveNode{Change: change, Token: review.Token})
	if err != nil {
		t.Fatal(err)
	}
	h.activate(t, "events", true)
	stopped, err := s.Recovery(me, api.EventRecoveryQuery{})
	if err != nil || len(stopped.Items) != 1 || stopped.Items[0].Follow == nil || stopped.Items[0].Follow.NodeRevision != f.NodeRevision || stopped.Items[0].CurrentRevision != n.Revision {
		t.Fatal("expected a changed recovery target", stopped, err)
	}
	list, err := s.MySubscriptions(me, api.SubscriptionQuery{})
	if err != nil || list.Active != 0 || list.Pending != 1 || len(list.Items) != 1 {
		t.Fatal("revised device", list, err)
	}
	item := list.Items[0]
	if item.State != "changed" || item.Name != n.Name || item.Follow.Enabled || item.Follow.Revision != f.Revision+1 ||
		item.PreviousNodeRevision != f.NodeRevision || item.Follow.NodeRevision != n.Revision {
		t.Fatal("inbox lost the revision change", item)
	}
	stale := *stopped.Items[0].Follow
	stale.Enabled = true
	if _, err := s.Follow(me, stale); !errors.Is(err, access.ErrConflict) {
		t.Fatal("old node revision accepted", err)
	}
	if _, err := s.Follow(me, item.Follow); err != nil {
		t.Fatal("owner must still be able to unsubscribe", err)
	}
	if p, err := s.MySubscriptions(me, api.SubscriptionQuery{}); err != nil || p.Pending+p.Active != 0 || len(p.Items) != 0 {
		t.Fatal("cancelled subscription", p, err)
	}
	if p, err := s.Recovery(me, api.EventRecoveryQuery{}); err != nil || len(p.Items) != 0 {
		t.Fatal("cancelled subscription in recovery list", p, err)
	}
}

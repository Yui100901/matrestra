//go:build iot || rooms || sensors || complete

package host

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/events"
	journal "github.com/Yui100901/matrestra/internal/modules/events/app"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	"github.com/Yui100901/matrestra/internal/modules/notices"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func eventWorker(t *testing.T, h *sensorLab, s *journal.Service) *work.Worker {
	t.Helper()
	w := work.NewWorker(h.bus)
	s.Register(w)
	w.OnError = func(err error) { t.Fatal("worker", err) }
	w.Cycle(t.Context())
	return w
}
func watch(t *testing.T, h *sensorLab, s *journal.Service) context.Context {
	t.Helper()
	_, actor, _ := h.operator(t, "threshold", "telemetry.read", "events.read", "events.manage")
	config := api.Window{NodeID: h.node.ID, NodeRevision: h.node.Revision, Key: "temperature", Above: 30, Below: 28, Seconds: 60, Enabled: true}
	if _, err := s.Configure(h.viewer, config); !errors.Is(err, access.ErrDenied) {
		t.Fatal("reader wrote policy", err)
	}
	if got, err := s.Configure(actor, config); err != nil || got.Policy.Revision != 1 {
		t.Fatal(got, err)
	}
	if _, err := s.Configure(actor, config); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale policy", err)
	}
	return actor
}

func TestHTTPSObservationAlarmCycles(t *testing.T) {
	h := sensorFixture(t, events.Bundle, notices.Bundle)
	ctx := t.Context()
	s := eventService(h.runtime())
	box := noticeService(h.runtime())
	author := watch(t, h, s)
	listenerMember, listener, listenerGrant := h.operator(t, "subscriber", "telemetry.read", "events.read", "events.subscribe", "notices.read")
	_, other, _ := h.operator(t, "other", "notices.read")
	field := "property.temperature"
	follow, err := s.Follow(listener, api.Follow{NodeID: h.node.ID, NodeRevision: h.node.Revision, Field: field, Enabled: true})
	if err != nil || follow.Revision != 1 {
		t.Fatal(follow, err)
	}
	worker := eventWorker(t, h, s)
	feed := func(kind string, count int) {
		t.Helper()
		worker.Cycle(ctx)
		worker.Cycle(ctx)
		page, err := s.Feed(author, api.FeedQuery{NodeID: h.node.ID, Field: field})
		if err != nil || len(page.Items) != count || count > 0 && page.Items[0].Kind != kind {
			t.Fatal("journal", page, err)
		}
		mine, err := s.Feed(listener, api.FeedQuery{NodeID: h.node.ID, Field: field, Mine: true})
		if err != nil || len(mine.Items) != count {
			t.Fatal("subscriptions", mine, err)
		}
		inbox, err := box.List(listener, api.NoticeQuery{NodeID: h.node.ID})
		if err != nil || len(inbox.Items) != count || count > 0 && inbox.Items[0].EventID != page.Items[0].ID {
			t.Fatal("notices", inbox, err)
		}
		all, err := s.Feed(listener, api.FeedQuery{All: true, Mine: true, AlertsOnly: true})
		if err != nil || len(all.Items) != count || count > 0 && (all.Items[0].ID != page.Items[0].ID || all.Items[0].ValueJSON != "") {
			t.Fatal("global alerts", all, err)
		}
		notifications, err := box.List(listener, api.NoticeQuery{All: true})
		if err != nil || len(notifications.Items) != count || count > 0 && notifications.Items[0] != inbox.Items[0] {
			t.Fatal("global notices", notifications, err)
		}
		if count > 0 {
			t.Logf("transition=%s count=%d event=%s notice=%s", kind, count, page.Items[0].ID, inbox.Items[0].ID)
		}
	}
	high := h.value("temperature", "31", 1)
	h.report(t, high, "current")
	h.advance(59 * time.Second)
	feed("", 0)
	h.advance(time.Second)
	feed("sustained", 1)
	board, err := s.Board(listener, api.NodeRef{ID: h.node.ID})
	if err != nil || len(board.Windows) != 1 || !board.Windows[0].Active || len(board.Follows) != 1 || !board.Follows[0].Enabled {
		t.Fatal(board, err)
	}
	// The original sample and the upper threshold cannot create another alarm.
	if !h.report(t, high, "current").Duplicate {
		t.Fatal("duplicate observation")
	}
	h.report(t, h.value("temperature", "35", 2), "current")
	feed("sustained", 1)
	inbox, err := box.List(listener, api.NoticeQuery{NodeID: h.node.ID})
	if err != nil || len(inbox.Items) != 1 {
		t.Fatal(inbox, err)
	}
	mark := api.MarkNotice{NodeID: h.node.ID, ID: inbox.Items[0].ID}
	if _, err = box.Read(other, mark); !errors.Is(err, access.ErrDenied) {
		t.Fatal("cross-member access", err)
	}
	receipt, err := box.Read(listener, mark)
	if err != nil || receipt.ReadAt == 0 {
		t.Fatal(receipt, err)
	}
	h.advance(time.Second)
	if again, err := box.Read(listener, mark); err != nil || again != receipt {
		t.Fatal("mark changed", again, err)
	}
	h.report(t, h.value("temperature", "28", 3), "current")
	feed("sustained", 1)
	h.advance(time.Second)
	h.report(t, h.value("temperature", "27", 4), "current")
	feed("recovery", 2)
	h.advance(time.Second)
	h.report(t, h.value("temperature", "31", 5), "current")
	h.advance(60 * time.Second)
	feed("sustained", 3)
	h.advance(60 * time.Second)
	feed("expired", 4)
	h.advance(5 * time.Second)
	feed("expired", 4)
	h.report(t, h.value("temperature", "31", 6), "current")
	feed("fresh", 5)
	h.advance(time.Minute)
	feed("fresh", 5)
	for _, tc := range []struct {
		actor context.Context
		count int
	}{{listener, 4}, {other, 0}} {
		unread, err := box.List(tc.actor, api.NoticeQuery{All: true, Unread: true})
		if err != nil || len(unread.Items) != tc.count {
			t.Fatal("global unread", unread, err)
		}
	}
	if _, err := s.Feed(listener, api.FeedQuery{All: true}); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("unrestricted feed", err)
	}
	if _, err := box.List(listener, api.NoticeQuery{All: true, NodeID: h.node.ID}); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("ambiguous query", err)
	}
	if err := h.s.Withdraw(h.admin, withdraw(listenerGrant)); err != nil {
		t.Fatal(err)
	}
	r := h.create(t, "other-target", "telemetry.read", "events.read", "events.subscribe", "notices.read")
	scope := domain.Whole
	scope.Node = "another"
	h.bind(t, listenerMember, r, scope)
	if denied, err := s.Feed(listener, api.FeedQuery{All: true, Mine: true}); err != nil || len(denied.Items) != 0 || denied.Next != 0 {
		t.Fatal("revoked feed", denied, err)
	}
	if denied, err := box.List(listener, api.NoticeQuery{All: true}); err != nil || len(denied.Items) != 0 || denied.Next != 0 {
		t.Fatal("revoked notices", denied, err)
	}
}
func TestHTTPSObservationRevokedBeforeDelivery(t *testing.T) {
	h := sensorFixture(t, events.Bundle, notices.Bundle)
	ctx := t.Context()
	s := eventService(h.runtime())
	w := eventWorker(t, h, s)
	_, viewer, _ := h.operator(t, "eventsReader", "events.read", "telemetry.events", "notices.read")
	member, sub, binding := h.operator(t, "listener", "events.read", "events.subscribe", "telemetry.events", "notices.read")
	q := api.FeedQuery{NodeID: h.node.ID, Field: "event.alert"}
	push := func(seq int64) {
		t.Helper()
		h.advance(time.Second)
		if _, err := h.client.ReportEvent(ctx, h.value("alert", `{"hot":true}`, seq)); err != nil {
			t.Fatal(err)
		}
	}
	push(1)
	if page, err := s.Feed(viewer, q); err != nil || len(page.Items) != 1 {
		t.Fatal("unsubscribed event", page, err)
	}
	f := api.Follow{NodeID: h.node.ID, NodeRevision: h.node.Revision, Field: q.Field, Enabled: true}
	if _, err := s.Follow(viewer, f); !errors.Is(err, access.ErrDenied) {
		t.Fatal("read implies subscription", err)
	}
	if _, err := s.Follow(sub, f); err != nil {
		t.Fatal(err)
	}
	w.Cycle(ctx)
	q.Mine = true
	if page, err := s.Feed(sub, q); err != nil || len(page.Items) != 0 {
		t.Fatal("prior delivery", page, err)
	}
	push(2)
	if err := h.s.Withdraw(h.admin, withdraw(binding)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Feed(sub, q); !errors.Is(err, access.ErrDenied) {
		t.Fatal("withdrawal", err)
	}
	// Recreating equivalent rights cannot revive the pending delivery or future subscription.
	r := h.create(t, "regranted", "events.read", "events.subscribe", "telemetry.events", "notices.read")
	h.bind(t, member, r, domain.Whole)
	w.Cycle(ctx)
	push(3)
	w.Cycle(ctx)
	box := noticeService(h.runtime())
	if inbox, err := box.List(sub, api.NoticeQuery{NodeID: h.node.ID}); err != nil || len(inbox.Items) != 0 {
		t.Fatal("stale grants", inbox, err)
	}
	if page, err := s.Feed(sub, q); err != nil || len(page.Items) != 0 {
		t.Fatal(page, err)
	}
	q.Mine = false
	if page, err := s.Feed(viewer, q); err != nil || len(page.Items) != 3 {
		t.Fatal(page, err)
	}
}
func TestHTTPSObservationNoInboxProvider(t *testing.T) {
	h := sensorFixture(t, events.Bundle)
	s := eventService(h.runtime())
	a := watch(t, h, s)
	eventWorker(t, h, s)
	h.report(t, h.value("temperature", "31", 1), "current")
	h.advance(45 * time.Second)
	h.stop()
	h.reopen()
	h.s = newAccounts(t, h.lab)
	s = eventService(h.runtime())
	w := eventWorker(t, h, s)
	h.now = h.now.Add(15 * time.Second)
	w.Cycle(t.Context())
	w.Cycle(t.Context())
	page, err := s.Feed(a, api.FeedQuery{NodeID: h.node.ID, Field: "property.temperature"})
	if err != nil || len(page.Items) != 1 || page.Items[0].Kind != "sustained" {
		t.Fatal("restart", page, err)
	}
}

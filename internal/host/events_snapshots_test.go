//go:build iot || rooms || sensors || complete

package host

import (
	"errors"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/events"
	"github.com/Yui100901/matrestra/internal/modules/notices"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestAlarmSnapshotAcrossRuleAndAccessChanges(t *testing.T) {
	h := sensorFixture(t, events.Bundle, notices.Bundle)
	s := eventService(h.runtime())
	author := watch(t, h, s)
	_, reader, grant := h.operator(t, "subscriber", "telemetry.read", "events.read", "events.subscribe", "notices.read")
	const field = "property.temperature"
	if _, err := s.Follow(reader, api.Follow{NodeID: h.node.ID, NodeRevision: h.node.Revision, Field: field, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	w := eventWorker(t, h, s)
	h.report(t, h.value("temperature", "31", 1), "current")
	h.advance(time.Minute)
	w.Cycle(t.Context())
	w.Cycle(t.Context())
	h.advance(time.Second)
	h.report(t, h.value("temperature", "27", 2), "current")
	w.Cycle(t.Context())
	w.Cycle(t.Context())
	page, err := s.Feed(reader, api.FeedQuery{All: true, Mine: true, AlertsOnly: true})
	if err != nil || len(page.Items) != 2 || page.Items[0].Cycle == "" || page.Items[0].Cycle != page.Items[1].Cycle {
		t.Fatal(page, err)
	}
	if _, err := s.Configure(author, api.Window{NodeID: h.node.ID, NodeRevision: h.node.Revision, Key: "temperature", Above: 40, Below: 38, Seconds: 90, Revision: 1, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	for i, e := range page.Items {
		value := []float64{27, 31}[i]
		for _, q := range []api.FeedQuery{
			{All: true, Mine: true, EventIDs: []string{e.ID}},
			{NodeID: h.node.ID, Field: field, EventIDs: []string{e.ID}},
		} {
			got, err := s.Feed(reader, q)
			if err != nil || len(got.Items) != 1 || got.Items[0].ID != e.ID || got.Items[0].PolicyRevision != 1 || q.All && got.Items[0].ValueJSON != "" {
				t.Fatal(got, err)
			}
			if a := got.Items[0].Alarm; a == nil || a.Value != value || a.Above != 30 || a.Below != 28 || a.Seconds != 60 {
				t.Fatal("snapshot changed", a)
			}
		}
	}
	if err := h.s.Withdraw(h.admin, withdraw(grant)); err != nil {
		t.Fatal(err)
	}
	got, err := s.Feed(reader, api.FeedQuery{All: true, Mine: true, EventIDs: []string{page.Items[0].ID}})
	if len(got.Items) != 0 || err != nil && !errors.Is(err, access.ErrDenied) {
		t.Fatal("read after revocation", got, err)
	}
}

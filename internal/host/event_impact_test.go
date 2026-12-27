//go:build iot || rooms || sensors || complete

package host

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/events"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	"github.com/Yui100901/matrestra/internal/platform/lifecycle"
)

func TestEventStopImpact(t *testing.T) {
	h := sensorFixture(t, events.Bundle)
	s := eventService(h.runtime())
	member, operator := h.account(t, "impact-user")
	h.bind(t, member, h.builtin(t, "platform_admin"), domain.Whole)
	preview := func(windows, subscriptions int) api.ModuleImpact {
		t.Helper()
		plan, err := h.Preview(operator, "events", false)
		if err != nil || plan.Token == "" || plan.Outstanding != 0 || plan.Waiting != 0 || len(plan.Configurations) != 2 {
			t.Fatal(plan, err)
		}
		for i, want := range []int{windows, subscriptions} {
			v := plan.Configurations[i]
			if v.Code != []string{"event_windows", "event_subscriptions"}[i] || (want < 0 && v.Count != nil) || (want >= 0 && (v.Count == nil || *v.Count != want)) {
				t.Fatal("counts", i, v, want)
			}
		}
		data, err := json.Marshal(plan)
		if err != nil || strings.Contains(string(data), "private-member") || strings.Contains(string(data), h.node.ID) {
			t.Fatal("unexpected impact detail")
		}
		return plan
	}
	stale := func(plan api.ModuleImpact) {
		t.Helper()
		if _, err := h.Apply(operator, plan.Token); !errors.Is(err, lifecycle.ErrConflict) {
			t.Fatal("stale plan", err)
		}
	}
	write := func(stmt string) {
		t.Helper()
		if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error { _, err := tx.ExecContext(ctx, stmt); return err }); err != nil {
			t.Fatal(err)
		}
	}
	preview(-1, -1)
	r := h.create(t, "impact", "events.read", "events.manage", "telemetry.read", "telemetry.events")
	partial := domain.Whole
	partial.Node = h.node.ID
	h.bind(t, member, r, partial)
	preview(-1, -1)
	full := h.bind(t, member, r, domain.Whole)
	empty := preview(0, 0)
	watch(t, h, s)
	_, listener, _ := h.operator(t, "listener", "events.read", "events.subscribe", "telemetry.read")
	follow, err := s.Follow(listener, api.Follow{NodeID: h.node.ID, NodeRevision: h.node.Revision, Field: "property.temperature", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	stale(empty)
	preview(1, 1) // Discard a preview without applying it.
	swapped := preview(1, 1)
	follow.Enabled = false
	if _, err := s.Follow(listener, follow); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Follow(listener, api.Follow{NodeID: h.node.ID, NodeRevision: h.node.Revision, Field: "property.brightness", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	stale(swapped)
	write(`INSERT INTO event_subscriptions(space_id,node_id,field,member_id,revision,enabled,after_seq,payload) VALUES('another','other','property.temperature','private-member',1,1,0,'{}')`)
	invisible := preview(1, 1)
	write(`UPDATE event_subscriptions SET node_id='different' WHERE space_id='another'`)
	stale(invisible)
	expired := preview(1, 1)
	h.advance(time.Minute)
	stale(expired)
	revoked := preview(1, 1)
	if err := h.s.Withdraw(h.admin, withdraw(full)); err != nil {
		t.Fatal(err)
	}
	stale(revoked)
	redacted := preview(-1, -1)
	write("DROP TABLE event_windows")
	if v, err := h.Preview(operator, "events", false); !errors.Is(err, lifecycle.ErrImpact) || v.Token != "" || len(v.Configurations) > 0 {
		t.Fatal("failed count", v, err)
	}
	if _, err := h.Apply(operator, redacted.Token); !errors.Is(err, lifecycle.ErrImpact) {
		t.Fatal("applied despite failed count", err)
	}
}

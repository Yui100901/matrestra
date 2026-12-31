//go:build complete

package host

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func TestNotificationThresholdRecipients(t *testing.T) {
	m := featurePorts{}.serviceMailbox(t)
	_, second, _ := m.operator(t, "second-reader", "notifications.receive", "services.read")
	first := m.sender
	a := m.verify(t, first, "first@example.org")
	b := m.verify(t, second, "second@example.org")
	if a.Minimum != "normal" || b.Minimum != "normal" {
		t.Fatal("unexpected default")
	}
	for _, bad := range []api.EmailPreferences{
		{Revision: a.Revision, Minimum: "unknown"},
		{Revision: a.Revision, Minimum: "normal", Remove: true},
	} {
		if _, err := m.service.Preferences(first, bad); !errors.Is(err, access.ErrInvalid) {
			t.Fatal("accepted invalid preference", err)
		}
	}
	choose := func(ctx context.Context, p api.EmailProfile, level string) api.EmailProfile {
		t.Helper()
		r, err := m.service.Preferences(ctx, api.EmailPreferences{Revision: p.Revision, Services: true, Minimum: level})
		if err != nil || !r.Services || r.Revision != p.Revision+1 {
			t.Fatal("save", err)
		}
		return r
	}
	a = choose(first, a, "failure")
	a = choose(first, a, "")
	if a.Minimum != "failure" {
		t.Fatal("legacy caller cleared minimum")
	}
	me, err := m.s.Me(first)
	if err != nil {
		t.Fatal(err)
	}
	notify := func(id, kind, cause string, want bool) {
		t.Helper()
		err := m.bus.DB.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
			return m.service.ServiceAlert(ctx, tx, me.Space.ID, "site", api.ServiceEvent{IncidentID: id, Kind: kind, Cause: cause})
		})
		if want && err != nil || !want && !errors.Is(err, work.ErrUnavailable) {
			t.Fatal("unexpected admission", id, kind, err)
		}
	}
	notify("slow", "open", "latency", false)
	notify("down", "open", "status", true)
	m.tick(t)
	m.latest(t, first, "sent")
	if len(m.sent) != 3 || m.sent[2].To != "first@example.org" {
		t.Fatal("unexpected fault recipient")
	}
	// The second reader opted in only after the incident opened. The
	// original reader excluded recovery, so neither should receive it.
	b = choose(second, b, "normal")
	notify("down", "recovered", "", false)
	notify("cert", "open", "certificate_expiring", true)
	m.tick(t)
	notify("cert", "recovered", "", true)
	m.tick(t)
	if len(m.sent) != 5 || m.sent[3].To != "second@example.org" || m.sent[4].To != "second@example.org" {
		t.Fatal("wrong opening or recovery recipients")
	}
	notify("slow-again", "open", "latency", true)
	m.latest(t, second, "queued")
	b = choose(second, b, "failure")
	m.tick(t)
	m.latest(t, second, "cancelled")
	if len(m.sent) != 5 {
		t.Fatal("pending message ignored new threshold")
	}
	m.activate(t, "notifications", false)
	m.activate(t, "notifications", true)
	reset, err := m.service.Profile(second)
	if err != nil || reset.Minimum != "normal" || reset.Services || reset.Revision <= b.Revision {
		t.Fatal("suspension retained preferences", err)
	}
}

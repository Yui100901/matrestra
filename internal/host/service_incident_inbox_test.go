package host

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/services/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestServiceIncidentInbox(t *testing.T) {
	l := newIncidentLab(t)
	a, first := l.account(t, "responder")
	b, second := l.account(t, "backup")
	role := l.create(t, "服务值班", "services.read", "services.manage")
	scope := contract.Scope(l.policy.ID)
	grant := l.bind(t, a, role, scope)
	l.bind(t, b, role, scope)
	check := func(ctx context.Context, subscribed bool, count int, want error) string {
		t.Helper()
		items := []api.NotificationItem{}
		err := l.s.Run(ctx, "services.incident_inbox", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
			return l.svc.IncidentInbox(ctx, tx, a, api.NotificationSubscription{Incidents: subscribed}, func(v api.NotificationItem) { items = append(items, v) })
		})
		if !errors.Is(err, want) || len(items) != count {
			t.Fatal(items, err)
		}
		if count == 0 {
			return ""
		}
		v := items[0]
		if v.Target != l.policy.ID || v.IncidentID != l.ref.IncidentID || v.Kind != "assigned" || v.Name != l.policy.Name || v.Source != "incidents" || v.At != l.at {
			t.Fatal(v)
		}
		return v.ID
	}
	transfer := func(to api.Member) {
		t.Helper()
		c, err := l.cases.Detail(l.manager, l.ref)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range c.Candidates {
			if r.ID == to.ID {
				l.command(t, l.manager, api.ServiceIncidentApply{Revision: c.Revision, Action: "transfer", OwnerID: to.ID, OwnerRevision: r.Revision, Note: "跟进"}, nil)
				return
			}
		}
		t.Fatal("no recipient", to.ID)
	}
	l.command(t, l.manager, api.ServiceIncidentApply{Action: "claim"}, nil)
	check(l.manager, true, 0, nil)
	transfer(a)
	check(first, false, 0, nil)
	old := check(first, true, 1, nil)
	check(second, true, 0, nil)
	l.command(t, first, api.ServiceIncidentApply{Action: "note", Revision: 2, Note: "排查中"}, nil)
	if check(first, true, 1, nil) != old {
		t.Fatal("note replaced read receipt")
	}
	transfer(b)
	check(first, true, 0, nil)
	check(second, true, 1, nil)
	transfer(a)
	check(second, true, 0, nil)
	if check(first, true, 1, nil) == old {
		t.Fatal("new handoff reused read receipt")
	}
	if err := l.s.Withdraw(l.admin, withdraw(grant)); err != nil {
		t.Fatal(err)
	}
	check(first, true, 0, access.ErrDenied)
	check(first, false, 0, access.ErrDenied)
	transfer(b)
	check(second, true, 1, nil)
	l.good = true
	l.probe(t)
	check(second, true, 0, nil)
}

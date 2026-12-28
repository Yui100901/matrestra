//go:build complete

package host

import (
	"errors"
	"fmt"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestDeliveryExternalInbox(t *testing.T) {
	h := externalFixture(t)
	inbox := inboxFixture(t, h.roleLab, featurePorts{delivery: h.svc})
	out := h.createJob(t, 4)
	j := out.Job
	q := api.NotificationInboxQuery{Source: "externalJobs"}
	for range 2 {
		h.post(t, j.ID, out.Token, fmt.Sprintf(`{"result":"FAILED","plannedAt":%d}`, j.NextDue), 201)
	}
	page, err := inbox.Inbox(h.actor, q)
	if err != nil || len(page.Items) != 1 || page.Items[0].Kind != "failed" || page.Items[0].Target != j.ID || page.Items[0].Due != j.NextDue {
		t.Fatal("job notification", page, err)
	}
	if _, err = inbox.ReadNotifications(h.actor, api.NotificationRead{IDs: []string{page.Items[0].ID}, Query: q}); err != nil {
		t.Fatal(err)
	}
	h.post(t, j.ID, out.Token, fmt.Sprintf(`{"result":"SUCCESS","plannedAt":%d}`, j.NextDue), 201)
	if page, err = inbox.Inbox(h.actor, q); err != nil || page.Total != 2 || page.Unread != 1 {
		t.Fatal("recovery", page, err)
	}
	p := page.Subscription
	p.ExternalJobs = false
	if page, err = inbox.Subscribe(h.actor, p); err != nil || page.Total != 0 {
		t.Fatal("disabled", page, err)
	}
	p = page.Subscription
	p.ExternalJobs = true
	if page, err = inbox.Subscribe(h.actor, p); err != nil || page.Total != 2 || page.Unread != 1 {
		t.Fatal("resubscribed", page, err)
	}
	if err = h.s.Withdraw(h.admin, withdraw(h.grant)); err != nil {
		t.Fatal(err)
	}
	if _, err = inbox.Inbox(h.actor, q); !errors.Is(err, access.ErrDenied) {
		t.Fatal("revocation", err)
	}
	h.post(t, j.ID, out.Token, `{"result":"SUCCESS"}`, 401)
	h.tick(t, j.NextDue)
	var active bool
	if err = h.db.Read().QueryRow("SELECT enabled OR digest IS NOT NULL FROM delivery_external_jobs WHERE id=?", j.ID).Scan(&active); err != nil || active {
		t.Fatal("lost owner", active, err)
	}
}

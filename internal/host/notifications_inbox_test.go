package host

import (
	"errors"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/notifications"
	"github.com/Yui100901/matrestra/internal/modules/vault"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestNotificationInboxStandalone(t *testing.T) {
	h := mailFixture(t, featureFixture(t, vault.Bundle, notifications.Bundle))
	_, reader, grant := h.operator(t, "listener", "notifications.receive")
	q := api.NotificationInboxQuery{}
	page, err := h.service.Inbox(reader, q)
	if err != nil || page.Sources == nil || page.Items == nil || len(page.Sources) != 0 || page.Total != 0 || page.Unread != 0 {
		t.Fatal("standalone module queried uninstalled sources", page, err)
	}
	for _, bad := range []api.NotificationInboxQuery{{Source: "users"}, {Level: "debug"}, {State: "all"}} {
		if _, err = h.service.Inbox(reader, bad); !errors.Is(err, access.ErrInvalid) {
			t.Fatal("invalid filter", bad, err)
		}
	}
	if _, err = h.service.Subscribe(reader, api.NotificationSubscription{Minimum: "unknown"}); !errors.Is(err, access.ErrInvalid) {
		t.Fatal(err)
	}
	pref := page.Subscription
	pref.Workflows = []api.NotificationWorkflowRule{{ProjectID: "absent", Mode: "failure"}}
	if _, err = h.service.Subscribe(reader, pref); !errors.Is(err, access.ErrDenied) {
		t.Fatal("unavailable project subscription", err)
	}
	if _, err = h.service.ReadNotifications(reader, api.NotificationRead{}); !errors.Is(err, access.ErrInvalid) {
		t.Fatal(err)
	}
	if _, err = h.service.ReadNotifications(reader, api.NotificationRead{IDs: []string{"forged"}}); !errors.Is(err, access.ErrDenied) {
		t.Fatal(err)
	}
	if err = h.s.Withdraw(h.admin, withdraw(grant)); err != nil {
		t.Fatal(err)
	}
	if _, err = h.service.Inbox(reader, q); !errors.Is(err, access.ErrDenied) {
		t.Fatal("withdrawn recipient", err)
	}
	if len(h.sent) != 0 {
		t.Fatal("inbox sent email")
	}
}

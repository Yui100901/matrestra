package host

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/notifications"
	"github.com/Yui100901/matrestra/internal/modules/vault"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Both the project source and the SMTP sender are local test doubles. The
// real personal subscription, mailbox, inbox, ACL and outbox remain active.
func TestNotificationProjectResults(t *testing.T) {
	h := mailFixture(t, featureFixture(t, vault.Bundle, notifications.Bundle))
	s := h.service
	_, reader, _ := h.operator(t, "projectuser", "notifications.receive")
	_, other, _ := h.operator(t, "seconduser", "notifications.receive")
	ref := api.NotificationProjectStage{ProjectID: "one", Stage: "build"}
	p := api.NotificationSubscription{Minimum: "warning", ProjectStages: []api.NotificationProjectStage{ref}}
	if _, err := s.Subscribe(reader, p); !errors.Is(err, access.ErrDenied) {
		t.Fatal("missing provider", err)
	}
	var space string
	visible := true
	s.ProjectChoices = func(_ context.Context, _ *sql.Tx, a access.Subject) ([]api.NotificationProject, error) {
		space = a.Space
		if !visible {
			return nil, nil
		}
		return []api.NotificationProject{{ID: "one", Name: "Project", Stages: []string{"build", "deploy"}}}, nil
	}
	results := map[string]string{}
	s.ProjectTask = func(_ context.Context, _ *sql.Tx, a access.Subject, project, stage, provider, id string) (api.NotificationItem, string, error) {
		if !visible || a.Space != space || project != "one" || provider != stage {
			return api.NotificationItem{}, "", access.ErrDenied
		}
		return api.NotificationItem{Stage: stage, Target: id, ProjectID: project, Name: "Project", At: 10, Kind: "result", Level: results[id]}, "stamp", nil
	}
	for _, bad := range []api.NotificationProjectStage{{ProjectID: "two", Stage: "build"}, {ProjectID: "one", Stage: "protection"}} {
		if _, err := s.Subscribe(reader, api.NotificationSubscription{Minimum: "normal", ProjectStages: []api.NotificationProjectStage{ref, bad}}); !errors.Is(err, access.ErrDenied) {
			t.Fatal("accepted hidden selection", err)
		}
	}
	if _, err := s.Subscribe(reader, api.NotificationSubscription{Minimum: "normal", ProjectStages: []api.NotificationProjectStage{ref, ref}}); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("duplicate", err)
	}
	page, err := s.Subscribe(reader, p)
	if err != nil || len(page.Projects) != 1 || len(page.Subscription.ProjectStages) != 1 {
		t.Fatal(page, err)
	}
	p = page.Subscription
	// Saving a field from an older client must not erase a selection the
	// client has no control for. An explicit [] still means unsubscribe.
	legacy := api.NotificationSubscription{Minimum: p.Minimum, Revision: p.Revision, Operations: true}
	page, err = s.Subscribe(reader, legacy)
	if err != nil || len(page.Subscription.ProjectStages) != 1 || page.Subscription.ProjectStages[0] != ref {
		t.Fatal("legacy client dropped subscription", page, err)
	}
	if _, err := s.Subscribe(reader, p); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale subscription", err)
	}
	p = page.Subscription
	emit := func(project, stage, id, level string) {
		t.Helper()
		results[id] = level
		if err := h.bus.DB.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
			return s.ProjectResult(ctx, tx, space, project, stage, id)
		}); err != nil {
			t.Fatal(err)
		}
	}
	q := api.NotificationInboxQuery{Source: "projects"}
	emit("one", "build", "success", "normal")
	emit("two", "build", "wrong-project", "failure")
	emit("one", "deploy", "wrong-stage", "failure")
	for range 2 {
		emit("one", "build", "warning", "warning")
	}
	page, err = s.Inbox(reader, q)
	if err != nil || page.Unread != 1 || len(page.Items) != 1 || page.Items[0].Target != "warning" || len(h.sent) != 0 {
		t.Fatal("personal inbox", page, err)
	}
	read := api.NotificationRead{IDs: []string{page.Items[0].ID}, Query: q}
	if _, err = s.ReadNotifications(other, read); !errors.Is(err, access.ErrDenied) {
		t.Fatal("foreign read", err)
	}
	if page, err = s.ReadNotifications(reader, read); err != nil || page.Unread != 0 || page.Items[0].ReadAt == 0 {
		t.Fatal(page, err)
	}
	profile := h.verify(t, reader, "automation@example.test")
	emit("one", "build", "no-mail", "failure")
	h.tick(t)
	if len(h.sent) != 1 {
		t.Fatal("email without opt-in")
	}
	profile, err = s.Preferences(reader, api.EmailPreferences{Revision: profile.Revision, ProjectResults: true})
	if err != nil || !profile.ProjectResults || profile.Devices || profile.Services {
		t.Fatal(profile, err)
	}
	emit("one", "build", "quiet", "normal")
	for range 2 {
		emit("one", "build", "send", "failure")
	}
	h.tick(t)
	if len(h.sent) != 2 || h.sent[1].Kind != "project" || h.sent[1].Code != "" || h.sent[1].To != "automation@example.test" {
		t.Fatal("delivery")
	}
	h.latest(t, reader, "sent")
	emit("one", "build", "minimum-raised", "warning")
	p.Minimum = "failure"
	page, err = s.Subscribe(reader, p)
	if err != nil || len(page.Items) != 2 {
		t.Fatal("new minimum", page, err)
	}
	for _, item := range page.Items {
		if item.Level != "failure" {
			t.Fatal("below minimum", item)
		}
	}
	p = page.Subscription
	h.tick(t)
	h.latest(t, reader, "cancelled")
	if len(h.sent) != 2 {
		t.Fatal("queued mail ignored a raised minimum")
	}
	emit("one", "build", "queued", "failure")
	h.latest(t, reader, "queued")
	visible = false
	h.tick(t)
	h.latest(t, reader, "cancelled")
	if len(h.sent) != 2 {
		t.Fatal("sent after permission was withdrawn")
	}
	if _, err = s.ReadNotifications(reader, read); !errors.Is(err, access.ErrDenied) {
		t.Fatal("read after permission was withdrawn", err)
	}
	if page, err = s.Inbox(reader, q); err != nil || len(page.Projects) != 0 || len(page.Subscription.ProjectStages) != 0 || page.Total != 0 {
		t.Fatal(page, err)
	}
	visible = true
	emit("one", "build", "pending", "failure")
	p.ProjectStages = []api.NotificationProjectStage{}
	page, err = s.Subscribe(reader, p)
	if err != nil || page.Total != 0 {
		t.Fatal("unsubscribe", page, err)
	}
	p = page.Subscription
	p.ProjectStages = []api.NotificationProjectStage{ref}
	if _, err = s.Subscribe(reader, p); err != nil {
		t.Fatal(err)
	}
	h.tick(t)
	h.latest(t, reader, "cancelled")
	if len(h.sent) != 2 {
		t.Fatal("resubscription revived stale mail")
	}
}

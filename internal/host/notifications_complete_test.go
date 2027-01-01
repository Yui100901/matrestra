//go:build complete

package host

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/catalog"
	index "github.com/Yui100901/matrestra/internal/modules/catalog/app"
	"github.com/Yui100901/matrestra/internal/modules/engine"
	"github.com/Yui100901/matrestra/internal/modules/events"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	"github.com/Yui100901/matrestra/internal/modules/nodes"
	"github.com/Yui100901/matrestra/internal/modules/notices"
	"github.com/Yui100901/matrestra/internal/modules/notifications"
	"github.com/Yui100901/matrestra/internal/modules/projects"
	"github.com/Yui100901/matrestra/internal/modules/services"
	monitor "github.com/Yui100901/matrestra/internal/modules/services/app"
	"github.com/Yui100901/matrestra/internal/modules/services/probe"
	"github.com/Yui100901/matrestra/internal/modules/ssh"
	sshapp "github.com/Yui100901/matrestra/internal/modules/ssh/app"
	"github.com/Yui100901/matrestra/internal/modules/vault"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// The slim notifications build has no service alert source.
func (featurePorts) serviceMailbox(t *testing.T) *mailLab {
	t.Helper()
	h := featureFixture(t, catalog.Bundle, nodes.Bundle, services.Bundle, vault.Bundle, ssh.Bundle, projects.Bundle, engine.Bundle, notifications.Bundle)
	m := mailFixture(t, h)
	ports := featurePorts{engine: graphService(t, h), services: &monitor.Service{Runtime: h.runtime()}, servers: &sshapp.Service{Runtime: h.runtime()}}
	ports.attachNotifications(m.service)
	me, err := h.s.Me(m.sender)
	if err != nil {
		t.Fatal(err)
	}
	h.bind(t, me.Member, h.create(t, "service-alerts", "projects.read", "engine.read", "services.read", "nodes.read", "ssh.read", "ssh.collect"), domain.Whole)
	return m
}

func TestNotificationPreferences(t *testing.T) {
	h := featureFixture(t, catalog.Bundle, services.Bundle, vault.Bundle, notifications.Bundle)
	m := mailFixture(t, h)
	ports := featurePorts{services: &monitor.Service{Runtime: h.runtime()}}
	ports.attachNotifications(m.service)
	person, user, _ := h.operator(t, "listener", "notifications.receive")
	enable := api.EmailPreferences{Services: true}
	if _, err := m.service.Preferences(user, enable); !errors.Is(err, access.ErrDenied) {
		t.Fatal("unverified subscription", err)
	}
	p := m.verify(t, user, "owned@example.org")
	enable.Revision = p.Revision
	if _, err := m.service.Preferences(user, enable); !errors.Is(err, access.ErrDenied) {
		t.Fatal("subscription without service access", err)
	}
	b := h.bind(t, person, h.create(t, "subscriber", "services.read"), domain.Whole)
	saved, err := m.service.Preferences(user, enable)
	if err != nil || !saved.Services || saved.Devices || saved.Revision != p.Revision+1 {
		t.Fatal("subscription", err)
	}
	if _, err := m.service.Preferences(user, enable); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale subscription", err)
	}
	if err := h.s.Withdraw(h.admin, withdraw(b)); err != nil {
		t.Fatal(err)
	}
	// Loss of read access must not prevent the member from opting out.
	off, err := m.service.Preferences(user, api.EmailPreferences{Revision: saved.Revision})
	if err != nil || off.Services || off.Revision != saved.Revision+1 {
		t.Fatal("opt out", err)
	}
	enable.Revision = off.Revision
	if _, err := m.service.Preferences(user, enable); !errors.Is(err, access.ErrDenied) {
		t.Fatal("resubscribed after revocation", err)
	}
	m.tick(t)
	if len(m.sent) != 1 || m.sent[0].Kind != "verify" {
		t.Fatal("preferences sent mail")
	}
	var count int
	if err := h.db.Read().QueryRow(`SELECT count(*) FROM audit_records
 WHERE target='notifications.preferences' AND action IN ('confirmation.issue','impact.issue')`).Scan(&count); err != nil || count != 0 {
		t.Fatal("unnecessary preference review", count, err)
	}
}

func TestNotificationSourcesDevice(t *testing.T) {
	h := sensorFixture(t, events.Bundle, notices.Bundle, vault.Bundle, notifications.Bundle)
	m := mailFixture(t, h.roleLab)
	m.advanceClock = h.advance
	s := eventService(h.runtime())
	ports := featurePorts{events: s}
	ports.attachNotifications(m.service)
	_, user, _ := h.operator(t, "listener", "notifications.receive", "telemetry.read", "events.read", "events.subscribe", "notices.read")
	p := m.verify(t, user, "device@example.org")
	if _, err := m.service.Preferences(user, api.EmailPreferences{Revision: p.Revision, Devices: true}); err != nil {
		t.Fatal(err)
	}
	watch(t, h, s)
	follow, err := s.Follow(user, api.Follow{NodeID: h.node.ID, NodeRevision: h.node.Revision, Field: "property.temperature", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	s.Register(m.worker)
	m.tick(t)
	h.report(t, h.value("temperature", "32", 1), "current")
	h.advance(time.Minute)
	for range 4 {
		m.tick(t)
	}
	if len(m.sent) != 2 || m.sent[1].To != "device@example.org" || m.sent[1].Kind != "device" {
		t.Fatal("missing device alert", len(m.sent))
	}
	m.latest(t, user, "sent")
	h.report(t, h.value("temperature", "27", 2), "current")
	m.tick(t)
	m.latest(t, user, "queued")
	follow.Enabled = false
	if _, err = s.Follow(user, follow); err != nil {
		t.Fatal(err)
	}
	m.tick(t)
	m.latest(t, user, "cancelled")
	if len(m.sent) != 2 {
		t.Fatal("unsubscribed delivery escaped")
	}
	m.activate(t, "notifications", false)
	m.tick(t)
	m.activate(t, "notifications", true)
	if after, err := m.service.Profile(user); err != nil || after.Ready || !after.Verified || after.Devices || after.Revision <= p.Revision+1 {
		t.Fatal("device preference survived module suspension", err)
	}
}

func TestNotificationSourcesService(t *testing.T) {
	h := featureFixture(t, catalog.Bundle, services.Bundle, vault.Bundle, notifications.Bundle)
	m := mailFixture(t, h)
	direct, err := probe.New("127.0.0.1/32")
	if err != nil {
		t.Fatal(err)
	}
	s := &monitor.Service{Runtime: h.runtime(), Index: index.Index, Direct: direct}
	ports := featurePorts{services: s}
	ports.attachNotifications(m.service)
	_, actor, _ := h.operator(t, "observer", "services.read", "services.create", "services.probe")
	person, user, _ := h.operator(t, "receiver", "notifications.receive")
	binding := h.bind(t, person, h.create(t, "read-alerts", "services.read"), domain.Whole)
	other, foreign, _ := h.operator(t, "another", "notifications.receive")
	scope := domain.Whole
	scope.Object = "different"
	h.bind(t, other, h.create(t, "other-only", "services.read"), scope)
	for i, ctx := range []context.Context{user, foreign} {
		p := m.verify(t, ctx, []string{"reader@example.org", "foreign@example.org"}[i])
		if _, err = m.service.Preferences(ctx, api.EmailPreferences{Revision: p.Revision, Services: true}); err != nil {
			t.Fatal(err)
		}
	}
	var status atomic.Int32
	status.Store(503)
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(int(status.Load())) }))
	defer endpoint.Close()
	policy := api.ServicePolicy{Name: "入口", Owner: "甲", IntervalSeconds: 30, Failures: 1, Enabled: true,
		Addresses: []api.ServiceAddress{{Source: "http", Label: "主站", Target: endpoint.URL, ExpectedStatus: 200, TimeoutMS: 2000}}}
	ticket, err := s.Review(actor, api.ServiceReview{Policy: policy})
	if err != nil {
		t.Fatal(err)
	}
	policy, err = s.Apply(actor, api.ServiceApply{Policy: policy, Token: ticket.Token})
	if err != nil {
		t.Fatal(err)
	}
	probeNow := func() api.ServiceDetail {
		detail, err := s.Probe(actor, api.ServiceRef{ID: policy.ID, Revision: policy.Revision})
		if err != nil {
			t.Fatal(err)
		}
		return detail
	}
	checkNotice := func(detail api.ServiceDetail, want bool) {
		t.Helper()
		for _, incident := range detail.Incidents {
			if incident.ClosedAt == 0 {
				if incident.Notified != want {
					t.Fatalf("alert admission got notified=%t, want %t", incident.Notified, want)
				}
				return
			}
		}
		t.Fatal("missing open incident")
	}
	detail := probeNow()
	checkNotice(detail, true)
	event := detail.Events[0]
	// Simulate replay of the same local outbox event.
	me, _ := h.s.Me(user)
	if err := h.bus.DB.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		return s.Notify(ctx, tx, me.Space.ID, policy.ID, event)
	}); err != nil {
		t.Fatal(err)
	}
	m.tick(t)
	m.tick(t)
	if len(m.sent) != 3 || m.sent[2].To != "reader@example.org" || m.sent[2].Kind != "service" {
		t.Fatal("duplicate, absent or unauthorized service delivery", len(m.sent))
	}
	status.Store(200)
	probeNow()
	m.latest(t, user, "queued")
	if err := h.s.Withdraw(h.admin, withdraw(binding)); err != nil {
		t.Fatal(err)
	}
	m.tick(t)
	m.latest(t, user, "cancelled")
	if len(m.sent) != 3 {
		t.Fatal("revoked service delivery escaped")
	}
	// No verified recipient may read this service now. A later grant must
	// not produce a recovery email for an incident that was never queued.
	status.Store(503)
	checkNotice(probeNow(), false)
	h.bind(t, person, h.create(t, "restored-read", "services.read"), domain.Whole)
	status.Store(200)
	probeNow()
	m.tick(t)
	if len(m.sent) != 3 {
		t.Fatal("recovery for undelivered service alert")
	}
	settings := m.settings
	settings.Enabled = false
	review, err := m.service.Review(m.sender, api.SMTPReview{Settings: settings})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = m.service.Apply(m.sender, api.SMTPApply{Settings: settings, Token: review.Token}); err != nil {
		t.Fatal(err)
	}
	status.Store(503)
	checkNotice(probeNow(), false)
	status.Store(200)
	probeNow()
	h.activate(t, "notifications", false)
	// A disabled optional transport must not roll back service monitoring.
	status.Store(503)
	checkNotice(probeNow(), false)
	h.activate(t, "notifications", true)
	if p, err := m.service.Profile(user); err != nil || p.Ready || !p.Verified || p.Services {
		t.Fatal("service preference survived module suspension", err)
	}
	status.Store(200)
	probeNow()
	m.tick(t)
	if len(m.sent) != 3 {
		t.Fatal("disabled channel replayed a service incident")
	}
}

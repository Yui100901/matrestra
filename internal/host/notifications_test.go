package host

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/notifications"
	mail "github.com/Yui100901/matrestra/internal/modules/notifications/app"
	"github.com/Yui100901/matrestra/internal/modules/notifications/transport"
	"github.com/Yui100901/matrestra/internal/modules/vault"
	vaultapp "github.com/Yui100901/matrestra/internal/modules/vault/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

type mailLab struct {
	*roleLab
	service           *mail.Service
	worker            *work.Worker
	sender, custodian context.Context
	senderGrant       api.Binding
	settings          api.SMTP
	secret, result    string
	sent              []transport.Message
	save              func(api.VaultChange, string) api.Credential
	credential        api.Credential
	advanceClock      func(time.Duration)
}

func (h *mailLab) Send(_ context.Context, v api.SMTP, value []byte, m transport.Message) string {
	if string(value) != h.secret || v != h.settings {
		return transport.Rejected
	}
	h.sent = append(h.sent, m)
	return h.result
}

func mailFixture(t *testing.T, h *roleLab) *mailLab {
	t.Helper()
	_, custodian, _ := h.operator(t, "keeper", "vault.manage")
	actor, sender, grant := h.operator(t, "mailer", "vault.use", "notifications.manage", "notifications.receive", "platform.audit")
	v, err := vaultapp.New(h.runtime(), h.keyFor(t, vaultapp.KeyPurpose))
	if err != nil {
		t.Fatal(err)
	}
	s, err := mail.New(h.runtime(), v, h.keyFor(t, mail.KeyPurpose))
	if err != nil {
		t.Fatal(err)
	}
	m := &mailLab{roleLab: h, service: s, sender: sender, senderGrant: grant, custodian: custodian, secret: rand.Text(), result: transport.Accepted}
	s.Sender = m
	m.worker = work.NewWorker(h.bus)
	m.worker.OnError = func(e error) { t.Fatal("mail worker", e) }
	s.Register(m.worker)
	m.worker.Cycle(t.Context())
	m.save = func(change api.VaultChange, value string) api.Credential {
		t.Helper()
		ticket, err := v.Review(custodian, api.VaultReview{Change: change, Value: value, Proof: operatorProof()})
		if err != nil {
			t.Fatal(err)
		}
		c, err := v.Apply(custodian, api.VaultApply{Change: change, Token: ticket.Token, Value: value})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	c := m.save(api.VaultChange{Action: "create", Name: "出站邮件", Purpose: "integration"}, m.secret)
	m.settings = api.SMTP{Enabled: true, Host: "smtp.example.org", Port: 465, From: "sender@example.org", Username: "sender", CredentialID: c.ID, Version: 1}
	m.credential = m.save(api.VaultChange{Action: "attach", ID: c.ID, Revision: c.Revision, Kind: "connection", Target: transport.Target(m.settings), MemberID: actor.ID}, "")
	review := api.SMTPReview{Settings: m.settings, Proof: operatorProof()}
	changed := review
	changed.Settings.Host = "other.example.org"
	if _, err := s.Review(sender, changed); !errors.Is(err, access.ErrDenied) {
		t.Fatal("redirected SMTP credential", err)
	}
	ticket, err := s.Review(sender, review)
	if err != nil {
		t.Fatal(err)
	}
	m.settings, err = s.Apply(sender, api.SMTPApply{Settings: m.settings, Token: ticket.Token})
	if err != nil || m.settings.Revision != 1 {
		t.Fatal("configure", err)
	}
	return m
}

func (h *mailLab) tick(t *testing.T) {
	t.Helper()
	if h.advanceClock != nil {
		h.advanceClock(2 * time.Second)
	} else {
		h.now = h.now.Add(2 * time.Second)
	}
	h.worker.Cycle(t.Context())
}
func (h *mailLab) request(t *testing.T, ctx context.Context, address string) string {
	t.Helper()
	ticket, err := h.service.ReviewEmail(ctx, api.EmailReview{Address: address})
	if err != nil {
		t.Fatal("review address", err)
	}
	req := api.EmailRequest{Address: address, Token: ticket.Token}
	bad := req
	bad.Address = "substituted@example.net"
	if _, err := h.service.RequestEmail(ctx, bad); !errors.Is(err, access.ErrConflict) {
		t.Fatal("replaced recipient", err)
	}
	n := len(h.sent)
	profile, err := h.service.RequestEmail(ctx, req)
	if err != nil || !profile.Ready || profile.PendingUntil == 0 || len(h.sent) != n {
		t.Fatal("queue verification", profile, err)
	}
	if _, err := h.service.RequestEmail(ctx, req); !errors.Is(err, access.ErrLimit) {
		t.Fatal("unthrottled resend", err)
	}
	h.tick(t)
	if len(h.sent) != n+1 || h.sent[n].To != address || len(h.sent[n].Code) != 8 {
		t.Fatal("wrong verification destination or code")
	}
	return h.sent[n].Code
}

func (h *mailLab) verify(t *testing.T, ctx context.Context, address string) api.EmailProfile {
	t.Helper()
	code := h.request(t, ctx, address)
	got, err := h.service.VerifyEmail(ctx, api.EmailVerify{Code: code})
	if err != nil || !got.Verified || got.Masked == address || got.Services || got.Devices || got.Mounts || got.Workflows {
		t.Fatal("verification", got, err)
	}
	if _, err := h.service.VerifyEmail(ctx, api.EmailVerify{Code: code}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("code replay", err)
	}
	return got
}
func (h *mailLab) testTicket(t *testing.T) api.SMTPTest {
	t.Helper()
	p, err := h.service.Profile(h.sender)
	if err != nil {
		t.Fatal(err)
	}
	ticket, err := h.service.ReviewEmail(h.sender, api.EmailReview{Action: "test", Revision: p.Revision})
	if err != nil {
		t.Fatal(err)
	}
	return api.SMTPTest{Revision: p.Revision, Token: ticket.Token}
}

func (h *mailLab) sendTest(t *testing.T) (api.MailItem, error) {
	t.Helper()
	return h.service.Test(h.sender, h.testTicket(t))
}

func (h *mailLab) latest(t *testing.T, ctx context.Context, state string) api.MailItem {
	t.Helper()
	page, err := h.service.History(ctx, api.MailQuery{})
	if err != nil || len(page.Items) == 0 || page.Items[0].State != state {
		t.Fatal("want", state, "got", page, err)
	}
	return page.Items[0]
}
func TestNotificationMailLifecycle(t *testing.T) {
	h := mailFixture(t, featureFixture(t, vault.Bundle, notifications.Bundle))
	_, user, _ := h.operator(t, "receiver", "notifications.receive")
	s := h.service
	if _, err := s.Settings(user); !errors.Is(err, access.ErrDenied) {
		t.Fatal("recipient saw channel", err)
	}
	if _, err := s.Test(h.sender, api.SMTPTest{}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("unverified test", err)
	}
	if _, err := s.History(user, api.MailQuery{All: true}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("foreign deliveries", err)
	}
	address := "notify@example.com"
	code := h.request(t, user, address)
	if _, err := s.VerifyEmail(h.sender, api.EmailVerify{Code: code}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("member replay", err)
	}
	for range 5 {
		if _, err := s.VerifyEmail(user, api.EmailVerify{Code: "invalid"}); !errors.Is(err, access.ErrDenied) {
			t.Fatal("invalid code", err)
		}
	}
	if _, err := s.VerifyEmail(user, api.EmailVerify{Code: code}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("attempt limit", err)
	}
	h.now = h.now.Add(time.Minute)
	code = h.request(t, user, address)
	h.now = h.now.Add(10 * time.Minute)
	if _, err := s.VerifyEmail(user, api.EmailVerify{Code: code}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("expired code", err)
	}
	h.verify(t, h.sender, "team@example.org")
	h.verify(t, user, address)
	if _, err := s.Test(user, api.SMTPTest{}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("recipient triggered test")
	}
	h.result = transport.Retry
	v, err := h.sendTest(t)
	if err != nil {
		t.Fatal(err)
	}
	h.tick(t)
	first := h.latest(t, h.sender, "queued")
	if first.ID != v.ID || first.Attempts != 1 || first.NextAt == 0 {
		t.Fatal("retry", first)
	}
	h.result = transport.Accepted
	h.now = time.UnixMilli(first.NextAt)
	h.tick(t)
	if got := h.latest(t, h.sender, "sent"); got.Attempts != 2 || got.ID != v.ID {
		t.Fatal("retry identity", got)
	}
	h.now = h.now.Add(time.Minute)
	h.result = transport.Unknown
	if _, err = h.sendTest(t); err != nil {
		t.Fatal(err)
	}
	h.tick(t)
	unknown := h.latest(t, h.sender, "unknown")
	n := len(h.sent)
	h.now = h.now.Add(10 * time.Minute)
	h.tick(t)
	if n != len(h.sent) {
		t.Fatal("ambiguous delivery retried")
	}
	decision := api.MailDecision{ID: unknown.ID, Action: "retry"}
	if _, err = s.ReviewDecision(h.sender, api.MailDecisionReview{Decision: decision}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("unsafe retry", err)
	}
	decision.Action = "confirmed"
	ticket, err := s.ReviewDecision(h.sender, api.MailDecisionReview{Decision: decision})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.ApplyDecision(h.sender, api.MailDecisionApply{Decision: decision, Token: ticket.Token}); err != nil {
		t.Fatal(err)
	}
	h.latest(t, h.sender, "confirmed")
	if _, err = h.sendTest(t); err != nil {
		t.Fatal(err)
	}
	h.save(api.VaultChange{Action: "rotate", ID: h.credential.ID, Revision: h.credential.Revision}, rand.Text())
	h.tick(t)
	h.latest(t, h.sender, "cancelled")
	if n != len(h.sent) {
		t.Fatal("revoked credential was used")
	}
	entries, err := h.s.Audit(h.sender)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(entries)
	if bytes.Contains(raw, []byte(h.secret)) || bytes.Contains(raw, []byte(address)) || bytes.Contains(raw, []byte(code)) {
		t.Fatal("audit leak")
	}
	rows, err := h.db.Read().QueryContext(t.Context(), "SELECT verified,pending FROM notification_email")
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var verified, pending []byte
		if err := rows.Scan(&verified, &pending); err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(verified, []byte("@example")) || bytes.Contains(pending, []byte("@example")) {
			t.Fatal("plaintext mailbox")
		}
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}
	h.activate(t, "notifications", false)
	h.tick(t)
	var clocks int
	if err := h.db.Read().QueryRow("SELECT count(*) FROM schedules WHERE module='notifications'").Scan(&clocks); err != nil || clocks != 0 {
		t.Fatal("disabled module retained or recreated timer", clocks, err)
	}
	if _, err := s.Settings(h.sender); !errors.Is(err, access.ErrDenied) {
		t.Fatal("disabled channel", err)
	}
	h.activate(t, "notifications", true)
	if settings, err := s.Settings(h.sender); err != nil || settings.Enabled {
		t.Fatal("channel silently resumed", err)
	}
}

// Verification expires after ten minutes. Bulk deliveries already waiting
// when a user subscribes must not consume the code's entire lifetime.
func TestNotificationMailVerificationPriority(t *testing.T) {
	h := mailFixture(t, featureFixture(t, vault.Bundle, notifications.Bundle))
	_, recipient, _ := h.operator(t, "recipient", "notifications.receive")
	h.verify(t, h.sender, "sender@example.org")
	pending, err := h.sendTest(t)
	if err != nil {
		t.Fatal(err)
	}
	h.now = h.now.Add(time.Second)
	h.result = transport.Retry
	code := h.request(t, recipient, "recipient@example.org")
	waiting := h.latest(t, recipient, "queued")
	h.result = transport.Accepted
	h.tick(t)
	if len(h.sent) != 3 || h.sent[2].ID != pending.ID || h.sent[2].Kind != "test" {
		t.Fatal("code in backoff blocked the waiting delivery")
	}
	h.now = time.UnixMilli(waiting.NextAt)
	h.tick(t)
	if len(h.sent) != 4 || h.sent[3].ID != waiting.ID || h.sent[3].Code != code {
		t.Fatal("retried verification changed")
	}
	if _, err := h.service.VerifyEmail(recipient, api.EmailVerify{Code: code}); err != nil {
		t.Fatal(err)
	}
}

// An application restart between accepting a message and persisting a
// receipt must require reconciliation, even if the platform retries the job.
func TestNotificationMailLostReceipt(t *testing.T) {
	h := mailFixture(t, featureFixture(t, vault.Bundle, notifications.Bundle))
	h.verify(t, h.sender, "test@example.org")
	if _, err := h.sendTest(t); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	h.now = h.now.Add(2 * time.Second)
	if err := h.bus.Tick(ctx, h.worker.Timers[0]); err != nil {
		t.Fatal(err)
	}
	j, err := h.bus.Claim(ctx, h.worker.Holder, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = h.service.AdvanceNotificationMail(ctx, j); err != nil {
		t.Fatal(err)
	}
	n := len(h.sent)
	h.latest(t, h.sender, "sending")
	h.now = h.now.Add(2 * time.Minute)
	for range 3 {
		h.tick(t)
	}
	h.latest(t, h.sender, "unknown")
	if len(h.sent) != n {
		t.Fatal("lost receipt resent")
	}
}

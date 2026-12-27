package host

import (
	"errors"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	"github.com/Yui100901/matrestra/internal/modules/notifications"
	"github.com/Yui100901/matrestra/internal/modules/notifications/transport"
	"github.com/Yui100901/matrestra/internal/modules/vault"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestNotificationChannelImpact(t *testing.T) {
	h := mailFixture(t, featureFixture(t, vault.Bundle, notifications.Bundle))
	s := h.service
	_, deputy, _ := h.operator(t, "deputy", "notifications.manage", "notifications.receive")
	h.verify(t, h.sender, "source@example.org")
	h.now = h.now.Add(time.Minute)
	code := h.request(t, h.sender, "new@example.org")
	off, next := h.settings, h.settings
	off.Enabled = false
	next.From = "other@example.org"
	if _, err := s.Review(h.sender, api.SMTPReview{Settings: next}); err == nil {
		t.Fatal("changed sender without reauthentication")
	}
	proof, err := s.Review(h.sender, api.SMTPReview{Settings: next, Proof: operatorProof()})
	if err != nil {
		t.Fatal(err)
	}
	ack, err := s.Review(h.sender, api.SMTPReview{Settings: off})
	if err != nil {
		t.Fatal(err)
	}
	altered := next
	altered.Username = "different"
	for _, in := range []api.SMTPApply{
		{Settings: next, Token: ack.Token}, {Settings: off, Token: proof.Token},
		{Settings: altered, Token: proof.Token}, {Settings: off}, {Settings: next},
	} {
		if _, err := s.Apply(h.sender, in); err == nil {
			t.Fatal("substitution or unconfirmed channel update")
		}
	}
	if _, err = h.sendTest(t); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Apply(h.sender, api.SMTPApply{Settings: next, Token: proof.Token}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("ignored newly queued mail", err)
	}
	if err = h.s.Withdraw(h.admin, withdraw(h.senderGrant)); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Apply(h.sender, api.SMTPApply{Settings: off, Token: ack.Token}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("revoked sender", err)
	}
	// Shutdown remains available even when the original sender and the
	// replacement operator can no longer use the referenced credential.
	impact, err := s.Preview(deputy, off)
	if err != nil || impact.Previous != h.settings || impact.Queued != 1 || impact.Pending != 1 {
		t.Fatal("wrong scope", err)
	}
	if _, err := s.Preview(deputy, next); !errors.Is(err, access.ErrDenied) {
		t.Fatal("unauthorized vault reference", err)
	}
	ack, err = s.Review(deputy, api.SMTPReview{Settings: off})
	if err != nil {
		t.Fatal(err)
	}
	stop := api.SMTPApply{Settings: off, Token: ack.Token}
	disabled, err := s.Apply(deputy, stop)
	if err != nil || disabled.Enabled || disabled.Revision != off.Revision+1 {
		t.Fatal("shutdown", err)
	}
	if _, err := s.Apply(deputy, stop); !errors.Is(err, access.ErrConflict) {
		t.Fatal("shutdown replay", err)
	}
	h.tick(t)
	all, err := s.History(deputy, api.MailQuery{All: true})
	if err != nil || len(all.Items) != 3 || all.Items[0].State != "cancelled" || all.Items[0].Kind != "delivery" || len(h.sent) != 2 {
		t.Fatal("queue not cancelled or recipient disclosed", err)
	}
	var n int
	if err := h.db.Read().QueryRow("SELECT count(*) FROM notification_email WHERE pending IS NOT NULL OR expires_at!=0").Scan(&n); err != nil || n != 0 {
		t.Fatal("retained pending verification", err)
	}
	if _, err := s.VerifyEmail(h.sender, api.EmailVerify{Code: code}); err == nil {
		t.Fatal("code valid after shutdown")
	}
}

func TestNotificationRecipientImpact(t *testing.T) {
	h := mailFixture(t, featureFixture(t, vault.Bundle, notifications.Bundle))
	s := h.service
	actor := h.sender
	p := h.verify(t, actor, "first@example.org")
	h.now = h.now.Add(time.Minute)
	old := h.request(t, actor, "change@example.org")
	remove := api.EmailPreferences{Revision: p.Revision, Remove: true}
	if _, err := s.Preferences(actor, remove); !errors.Is(err, access.ErrDenied) {
		t.Fatal("unconfirmed removal", err)
	}
	if _, err := s.Test(actor, api.SMTPTest{Revision: p.Revision}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("unconfirmed test", err)
	}
	for _, in := range []api.EmailReview{
		{Action: "test", Address: "other@example.org", Revision: p.Revision}, {Action: "remove", Revision: p.Revision + 1},
		{Action: "other"}, {Address: "invalid"},
	} {
		if _, err := s.ReviewEmail(actor, in); err == nil {
			t.Fatal("invalid impact request")
		}
	}
	review := api.EmailReview{Action: "remove", Revision: p.Revision}
	ack, err := s.ReviewEmail(actor, review)
	if err != nil {
		t.Fatal(err)
	}
	remove.Token = ack.Token
	test := h.testTicket(t)
	if _, err = s.Preferences(actor, api.EmailPreferences{Revision: p.Revision, Remove: true, Token: test.Token}); err == nil {
		t.Fatal("test acknowledgement unlinked email")
	}
	otherLogin := mustLogin(t, h.s, "east", "mailer", operatorProof().Password)
	if _, err := s.Test(otherLogin, test); !errors.Is(err, access.ErrDenied) {
		t.Fatal("session substitution", err)
	}
	if _, err = s.Test(actor, api.SMTPTest{Revision: p.Revision, Token: ack.Token}); err == nil {
		t.Fatal("removal sent a test")
	}
	h.now = h.now.Add(time.Minute)
	current := h.request(t, actor, "current@example.org")
	if _, err := s.Preferences(actor, remove); !errors.Is(err, access.ErrConflict) {
		t.Fatal("unlinked unseen pending destination", err)
	}
	if _, err := s.VerifyEmail(actor, api.EmailVerify{Code: old}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("replaced code accepted", err)
	}
	if p, err = s.VerifyEmail(actor, api.EmailVerify{Code: current}); err != nil || p.Masked != "c***@example.org" || p.PendingUntil != 0 {
		t.Fatal("ownership verification", err)
	}
	if _, err = s.Test(actor, test); !errors.Is(err, access.ErrConflict) {
		t.Fatal("old test sent to a new destination", err)
	}
	test = h.testTicket(t)
	results := make(chan error, 2)
	for range 2 {
		go func() { _, err := s.Test(actor, test); results <- err }()
	}
	x, y := <-results, <-results
	if x != nil && y != nil || !errors.Is(errors.Join(x, y), access.ErrLimit) {
		t.Fatal("duplicate test", x, y)
	}
	h.tick(t)
	if len(h.sent) != 4 || h.sent[3].To != "current@example.org" {
		t.Fatal("wrong recipient or duplicate")
	}
	h.now = h.now.Add(time.Minute)
	last := h.request(t, actor, "pending@example.org")
	review.Revision, remove.Revision = p.Revision, p.Revision
	ack, err = s.ReviewEmail(actor, review)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.s.CancelConfirmation(actor, api.CancelTicket{Token: ack.Token}); err != nil {
		t.Fatal(err)
	}
	remove.Token = ack.Token
	if _, err = s.Preferences(actor, remove); !errors.Is(err, access.ErrDenied) {
		t.Fatal("cancelled removal", err)
	}
	ack, err = s.ReviewEmail(actor, review)
	if err != nil {
		t.Fatal(err)
	}
	remove.Token = ack.Token
	if profile, err := s.Preferences(actor, remove); err != nil || profile.Verified || profile.PendingUntil != 0 || profile.Devices || profile.Services {
		t.Fatal("unlink", err)
	}
	if _, err = s.VerifyEmail(actor, api.EmailVerify{Code: last}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("pending code usable after unlink", err)
	}
	if _, err = s.Preferences(actor, remove); !errors.Is(err, access.ErrConflict) {
		t.Fatal("unlink replay", err)
	}
	// With no verified destination, removal cancels only the pending request.
	h.now = h.now.Add(time.Minute)
	pendingCode := h.request(t, actor, "pending-only@example.org")
	pending, err := s.Profile(actor)
	if err != nil || pending.Verified || pending.PendingUntil == 0 {
		t.Fatal("expected only a pending address", err)
	}
	ack, err = s.ReviewEmail(actor, api.EmailReview{Action: "remove", Revision: pending.Revision})
	if err != nil {
		t.Fatal(err)
	}
	cancel := api.EmailPreferences{Revision: pending.Revision, Remove: true, Token: ack.Token}
	if after, err := s.Preferences(actor, cancel); err != nil || after.Verified || after.PendingUntil != 0 {
		t.Fatal("cancel pending address", err)
	}
	if _, err := s.VerifyEmail(actor, api.EmailVerify{Code: pendingCode}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("cancelled code accepted", err)
	}
	var count int
	if err := h.db.Read().QueryRow(`SELECT count(*) FROM audit_records
 WHERE action='confirmation.issue' AND target LIKE 'notifications.%' AND outcome='ok'`).Scan(&count); err != nil || count != 1 {
		t.Fatal("only channel activation requires identity", count, err)
	}
	if err := h.db.Read().QueryRow(`SELECT count(*) FROM audit_records
 WHERE action='impact.consume' AND target='notifications.test' AND outcome='ok'`).Scan(&count); err != nil || count != 1 {
		t.Fatal("test audit", count, err)
	}
}

func TestNotificationVerificationRevocation(t *testing.T) {
	h := mailFixture(t, featureFixture(t, vault.Bundle, notifications.Bundle))
	m, user, binding := h.operator(t, "listener", "notifications.receive")
	s := h.service
	code := h.request(t, user, "listener@example.org")
	if err := h.s.Withdraw(h.admin, withdraw(binding)); err != nil {
		t.Fatal(err)
	}
	h.bind(t, m, h.create(t, "restored", "notifications.receive"), domain.Whole)
	if _, err := s.VerifyEmail(user, api.EmailVerify{Code: code}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("verification survived revocation and regrant", err)
	}
	h.now = h.now.Add(time.Minute)
	ticket, err := s.ReviewEmail(user, api.EmailReview{Address: "new@example.org"})
	if err != nil {
		t.Fatal(err)
	}
	h.now = h.now.Add(2 * time.Minute)
	if _, err = s.RequestEmail(user, api.EmailRequest{Address: "new@example.org", Token: ticket.Token}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("expired confirmation", err)
	}
	h.tick(t)
	if len(h.sent) != 1 {
		t.Fatal("unconfirmed delivery")
	}
}

func TestNotificationReconcileImpact(t *testing.T) {
	h := mailFixture(t, featureFixture(t, vault.Bundle, notifications.Bundle))
	s := h.service
	h.result = transport.Rejected
	h.request(t, h.sender, "failed@example.org")
	failed := h.latest(t, h.sender, "failed")
	review := func(id, action string) (api.MailDecisionApply, error) {
		d := api.MailDecision{ID: id, Action: action}
		ticket, err := s.ReviewDecision(h.sender, api.MailDecisionReview{Decision: d})
		return api.MailDecisionApply{Decision: d, Token: ticket.Token}, err
	}
	if _, err := review(failed.ID, "retry"); !errors.Is(err, access.ErrConflict) {
		t.Fatal("verification retry", err)
	}
	h.now = h.now.Add(time.Minute)
	h.result = transport.Accepted
	p := h.verify(t, h.sender, "test@example.org")
	h.result = transport.Rejected
	if _, err := h.sendTest(t); err != nil {
		t.Fatal(err)
	}
	h.tick(t)
	first := h.latest(t, h.sender, "failed")
	for i := 2; i <= 6; i++ {
		in, err := review(first.ID, "retry")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.ApplyDecision(h.sender, api.MailDecisionApply{Decision: in.Decision}); !errors.Is(err, access.ErrDenied) {
			t.Fatal("unconfirmed retry", err)
		}
		if v, err := s.ApplyDecision(h.sender, in); err != nil || v.State != "queued" || v.ID != first.ID {
			t.Fatal("retry", err)
		}
		h.tick(t)
		if v := h.latest(t, h.sender, "failed"); v.Attempts != i || v.ID != first.ID || v.CanRetry != (i < 6) {
			t.Fatal("retry limit", v)
		}
		if _, err := s.ApplyDecision(h.sender, in); err == nil {
			t.Fatal("replayed retry")
		}
	}
	if _, err := review(first.ID, "retry"); !errors.Is(err, access.ErrConflict) {
		t.Fatal("seventh attempt", err)
	}
	h.now = h.now.Add(time.Minute)
	h.result = transport.Unknown
	if _, err := h.sendTest(t); err != nil {
		t.Fatal(err)
	}
	h.tick(t)
	unknown := h.latest(t, h.sender, "unknown")
	abandon, err := review(unknown.ID, "abandoned")
	if err != nil {
		t.Fatal(err)
	}
	substitute := abandon
	substitute.Decision.Action = "confirmed"
	if _, err := s.ApplyDecision(h.sender, substitute); !errors.Is(err, access.ErrConflict) {
		t.Fatal("switched conclusion", err)
	}
	if _, err := s.ApplyDecision(h.sender, abandon); err != nil {
		t.Fatal(err)
	}
	h.tick(t)
	h.latest(t, h.sender, "abandoned")
	if len(h.sent) != 9 {
		t.Fatal("unexpected resend", len(h.sent))
	}
	h.now = h.now.Add(time.Minute)
	h.result = transport.Rejected
	if _, err = h.sendTest(t); err != nil {
		t.Fatal(err)
	}
	h.tick(t)
	latest := h.latest(t, h.sender, "failed")
	retry, err := review(latest.ID, "retry")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Preferences(h.sender, api.EmailPreferences{Revision: p.Revision}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ApplyDecision(h.sender, retry); err == nil {
		t.Fatal("retry after profile change")
	}
	if _, err = review(latest.ID, "retry"); err == nil {
		t.Fatal("review after profile change")
	}
	h.tick(t)
	if len(h.sent) != 10 {
		t.Fatal("obsolete retry escaped")
	}
}

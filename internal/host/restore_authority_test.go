package host

import (
	"errors"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/app"
	"github.com/Yui100901/matrestra/internal/modules/notifications"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// A snapshot may predate the first use of a temporary password, an SMTP
// receipt or the execution of an approved proposal. Exercise all restore
// hooks together in the same transaction used for offline resumption.
func TestRestorePendingAuthority(t *testing.T) {
	c := controlFlow(t, notifications.Bundle)
	h := c.roleLab
	m := mailFixture(t, h)
	m.verify(t, m.sender, "verified@example.org")
	h.now = h.now.Add(2 * time.Minute)
	code := m.request(t, m.sender, "pending@example.org")
	queued, err := m.sendTest(t)
	if err != nil || queued.State != "queued" {
		t.Fatal("mail not queued", err)
	}
	count := len(m.sent)
	c.set(t, true)
	approve := func() api.ControlRecord { return c.decide(t, c.reviewer, c.submit(t), "approve") }
	sent := c.decide(t, c.owner, approve(), "execute")
	pending := approve()
	proof := c.proof(t, c.owner, pending, "execute")
	person, _ := h.account(t, "ordinary")
	password := recoverMember(t, h, person, testSecret+"-before-restore")
	if err := h.s.ApplyMemberPassword(h.admin, password); err != nil {
		t.Fatal(err)
	}

	if err := h.db.Write(t.Context(), expireRestored(h.bundles)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.s.Me(h.admin); !errors.Is(err, app.ErrSession) {
		t.Fatal("restored session", err)
	}
	if _, err := h.s.Login(t.Context(), api.Login{Space: "east", Handle: person.Handle, Password: password.Change.Temporary}); !errors.Is(err, app.ErrSession) {
		t.Fatal("restored temporary password", err)
	}

	sender := mustLogin(t, h.s, "east", "mailer", operatorProof().Password)
	profile, err := m.service.Profile(sender)
	if err != nil || !profile.Verified || profile.Ready || profile.PendingUntil != 0 {
		t.Fatal("restored mail preferences", err)
	}
	if _, err := m.service.VerifyEmail(sender, api.EmailVerify{Code: code}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("restored email confirmation", err)
	}
	m.tick(t)
	// A historical queue cannot prove the original relay did not receive it.
	// Live cancellation is covered by TestNotificationSuspendRestart.
	if last := m.latest(t, sender, "unknown"); last.ID != queued.ID || last.Reason != "suspended" ||
		last.NextAt != 0 || last.CanRetry || len(m.sent) != count {
		t.Fatal("replayed mail or lost receipt")
	}

	owner := mustLogin(t, h.s, "east", "requester", operatorProof().Password)
	if _, err := c.ControlDecisionApply(owner, proof); err == nil {
		t.Fatal("replayed approval")
	}
	if list, err := c.AssistantControls(owner); err != nil || len(list.Grants) != 0 {
		t.Fatal("enabled restored policy", err)
	}
	if v, err := c.ControlReceipt(owner, api.ControlRef{ID: pending.ID}); err != nil || v.State != "revoked" || v.RunID != "" {
		t.Fatal("pending proposal survived", err)
	}
	if v, err := c.ControlReceipt(owner, api.ControlRef{ID: sent.ID}); err != nil || v.RunID != sent.RunID || v.Result != "success" {
		t.Fatal("existing receipt changed", err)
	}
}

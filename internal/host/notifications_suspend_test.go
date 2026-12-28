//go:build notifications || complete

package host

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/notifications"
	mail "github.com/Yui100901/matrestra/internal/modules/notifications/app"
	notificationshttp "github.com/Yui100901/matrestra/internal/modules/notifications/http"
	"github.com/Yui100901/matrestra/internal/modules/vault"
	vaultapp "github.com/Yui100901/matrestra/internal/modules/vault/app"
	"github.com/Yui100901/matrestra/internal/platform/lifecycle"
	"github.com/Yui100901/matrestra/internal/platform/work"
	"github.com/go-chi/chi/v5"
)

func (h *mailLab) reopenMail(t *testing.T) {
	t.Helper()
	h.reopen()
	h.s = newAccounts(t, h.lab)
	var err error
	h.Manager, err = lifecycle.New(t.Context(), h.bus, h.bundles, h.s.Authorize)
	if err != nil {
		t.Fatal(err)
	}
	v, err := vaultapp.New(h.runtime(), h.keyFor(t, vaultapp.KeyPurpose))
	if err != nil {
		t.Fatal(err)
	}
	h.service, err = mail.New(h.runtime(), v, h.keyFor(t, mail.KeyPurpose))
	if err != nil {
		t.Fatal(err)
	}
	h.service.Sender = h
	h.worker = work.NewWorker(h.bus)
	h.worker.OnError = func(e error) { t.Fatal("restarted worker", e) }
	h.service.Register(h.worker)
}

func (h *mailLab) checkMailRoute(t *testing.T, status int) {
	t.Helper()
	router := chi.NewRouter()
	notificationshttp.Mount(router, h.service)
	for _, name := range []string{"smtpSettings", "emailProfile"} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequestWithContext(h.sender, http.MethodGet, api.Path(name), nil))
		if w.Code != status {
			t.Fatal("mail endpoint", name, "got", w.Code, "want", status)
		}
	}
}

func (h *mailLab) checkDormant(t *testing.T, sent int) {
	t.Helper()
	h.checkMailRoute(t, http.StatusNotFound)
	h.tick(t)
	var clocks int
	if err := h.db.Read().QueryRow("SELECT count(*) FROM schedules WHERE module='notifications'").Scan(&clocks); err != nil || clocks != 0 || len(h.sent) != sent {
		t.Fatal("disabled notifications still active", clocks, len(h.sent), err)
	}
}

func TestNotificationSuspendRestart(t *testing.T) {
	h := mailFixture(t, featureFixture(t, vault.Bundle, notifications.Bundle))
	h.checkMailRoute(t, http.StatusOK)
	_, waiting, _ := h.operator(t, "waiting", "notifications.receive")
	verified := h.verify(t, h.sender, "checked@example.org")
	// Lose the worker's commit after the SMTP peer accepted the message.
	inflight, err := h.sendTest(t)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	h.now = h.now.Add(2 * time.Second)
	if err := h.bus.Tick(ctx, h.worker.Timers[0]); err != nil {
		t.Fatal(err)
	}
	job, err := h.bus.Claim(ctx, h.worker.Holder, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.service.AdvanceNotificationMail(ctx, job); err != nil {
		t.Fatal(err)
	}
	h.latest(t, h.sender, "sending")
	sent := len(h.sent)
	address := "waiting@example.org"
	ticket, err := h.service.ReviewEmail(waiting, api.EmailReview{Address: address})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.service.RequestEmail(waiting, api.EmailRequest{Address: address, Token: ticket.Token}); err != nil {
		t.Fatal(err)
	}
	pending := h.latest(t, waiting, "queued")
	h.activate(t, "notifications", false)
	h.checkDormant(t, sent)
	h.now = h.now.Add(2 * time.Minute)
	h.reopenMail(t)
	for range 3 {
		h.checkDormant(t, sent)
		if err := h.Recover(ctx); err != nil {
			t.Fatal(err)
		}
	}
	// A lost lease during drain is not permission to restart or replay it.
	// The stopped host's reconcile command processes this job separately
	// from the recipient-facing mail receipt.
	report, err := h.bus.Report(ctx)
	if err != nil || len(report.Pending) != 1 {
		t.Fatal("missing lost scheduler job", err)
	}
	item := report.Pending[0]
	if item.Kind != "job" || item.ID != job.ID || item.Module != "notifications" || item.State != "review" {
		t.Fatal("wrong lost job")
	}
	if preview, err := h.Preview(h.admin, "notifications", true); err != nil || preview.Token != "" || preview.State != lifecycle.Draining {
		t.Fatal("unresolved scheduler lease did not fence restart", err)
	}
	if err := h.bus.Reconcile(ctx, item, false); err != nil {
		t.Fatal(err)
	}
	h.reopenMail(t)
	h.checkDormant(t, sent)
	h.activate(t, "notifications", true)
	h.checkMailRoute(t, http.StatusOK)
	settings, err := h.service.Settings(h.sender)
	want := h.settings
	want.Enabled = false
	want.Revision++
	if err != nil || settings != want {
		t.Fatal("SMTP must be retained but off", err)
	}
	if p, err := h.service.Profile(h.sender); err != nil || p.Ready || !p.Verified || p.Masked != verified.Masked || p.Revision <= verified.Revision {
		t.Fatal("verified email not retained", err)
	}
	if p, err := h.service.Profile(waiting); err != nil || p.Ready || p.Verified || p.PendingUntil != 0 || p.PendingMasked != "" {
		t.Fatal("verification was not cleared", err)
	}
	if item := h.latest(t, waiting, "cancelled"); item.ID != pending.ID || item.Reason != "suspended" || item.NextAt != 0 {
		t.Fatal("missing cancellation")
	}
	if item := h.latest(t, h.sender, "unknown"); item.ID != inflight.ID || item.Reason != "suspended" || item.NextAt != 0 {
		t.Fatal("lost the ambiguous receipt")
	}
	settings.Enabled = true
	review, err := h.service.Review(h.sender, api.SMTPReview{Settings: settings, Proof: operatorProof()})
	if err != nil {
		t.Fatal(err)
	}
	h.settings, err = h.service.Apply(h.sender, api.SMTPApply{Settings: settings, Token: review.Token})
	if err != nil {
		t.Fatal(err)
	}
	h.tick(t)
	if len(h.sent) != sent {
		t.Fatal("old mail replayed")
	}
	fresh, err := h.sendTest(t)
	if err != nil {
		t.Fatal(err)
	}
	h.tick(t)
	if len(h.sent) != sent+1 || h.sent[sent].ID != fresh.ID {
		t.Fatal("expected only fresh mail after reactivation")
	}
}

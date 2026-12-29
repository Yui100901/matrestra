package host

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/lifecycle"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func TestRecoverySnapshotLicenseRevokedAfterBackup(t *testing.T) {
	h := licenseFixture(t)
	ctx := t.Context()
	keys := h.writeLicense(t, h.issueChange(7)).Keys
	active, unused := keys[0], keys[1]
	revoked := h.alter(t, h.license(t, keys[2].ID), "revoke", 0)
	blocked := h.alter(t, h.license(t, keys[3].ID), "ban", 0)
	h.bidder(t, "已到期终端", keys[4])
	expired := h.alter(t, h.license(t, keys[4].ID), "shorten", 3600)
	if expired.State != "expired" {
		t.Fatal("expected an expired license")
	}
	archived := h.alter(t, h.alter(t, h.license(t, keys[5].ID), "revoke", 0), "archive", 0)
	h.bidder(t, "核对通过的终端", keys[6])
	legitimate := h.license(t, keys[6].ID)
	holder := h.bidder(t, "席位持有者", active)
	lease := h.occupy(t, holder)
	before := h.seats(t, active.ID, 1).License
	renew := h.command(t, h.seller, changeLicense(before, "renew", 600))
	result, err := h.licensing.Apply(h.seller, renew)
	if err != nil || result.Repeated {
		t.Fatal("renew", err)
	}
	paid := h.seats(t, active.ID, 1).License
	if paid.ExpiresAt != before.ExpiresAt+600000 {
		t.Fatal("renewal missing")
	}
	// A normal restart must not make capacity available to a different client.
	h.reopen()
	h.s = newAccounts(t, h.lab)
	h.attach()
	h.attachLicense(t)
	onRestart := h.seats(t, active.ID, 1)
	if len(onRestart.Bindings) != 1 || onRestart.Bindings[0].SeatUntil != lease.ExpiresAt || onRestart.License.Revision != paid.Revision {
		t.Fatal("lease or license changed on restart")
	}
	pending := h.command(t, h.seller, changeLicense(paid, "renew", 120))
	restore := recoverySnapshot(t, h.lab)
	h.alter(t, paid, "revoke", 0)
	h.alter(t, h.license(t, unused.ID), "revoke", 0)
	h.seats(t, active.ID, 0)
	open := func(r *lab) {
		t.Helper()
		resumeRecovered(t, r)
		report, err := r.bus.Report(ctx)
		if err != nil || !errors.Is(r.bus.Resume(ctx, report.Instance), work.ErrReview) {
			t.Fatal("repeated resume", err)
		}
		r.now = time.Now()
		h.roleLab.lab = r
		h.s = newAccounts(t, r)
		if _, err := lifecycle.New(ctx, r.bus, r.bundles, h.s.Authorize); err != nil {
			t.Fatal(err)
		}
		h.attach()
		h.attachLicense(t)
		h.seller = mustLogin(t, h.s, "east", "issuer", operatorProof().Password)
		h.manager = mustLogin(t, h.s, "east", "publisher", operatorProof().Password)
	}
	open(restore())
	held := h.seats(t, active.ID, 0)
	if len(held.Bindings) != 0 || held.License.State != "revoked" || held.License.Revision != paid.Revision+1 || held.License.Generation != paid.Generation+1 ||
		len(held.Events) == 0 || held.Events[0].Action != "licenses.recovery_hold" || held.Events[0].Subject != "local" {
		t.Fatal("missing recovery hold")
	}
	// A backup taken during manual checks must preserve the original cause.
	open(recoverySnapshot(t, h.lab)())
	if next := h.seats(t, active.ID, 0); !reflect.DeepEqual(held.License, next.License) || !reflect.DeepEqual(held.Events, next.Events) {
		t.Fatal("a second recovery changed a pending hold")
	}
	if v := h.license(t, revoked.ID); v.State != revoked.State || v.Revision != revoked.Revision {
		t.Error("previous revocation changed")
	}
	if v := h.license(t, blocked.ID); v.State != blocked.State || v.Revision != blocked.Revision {
		t.Error("previous ban changed")
	}
	if v := h.license(t, expired.ID); !reflect.DeepEqual(v, expired) {
		t.Error("expired license changed")
	}
	if v := h.license(t, archived.ID); !reflect.DeepEqual(v, archived) {
		t.Error("archived license changed")
	}
	if replay, err := h.licensing.Apply(h.seller, renew); err != nil || !replay.Repeated || replay.Revision != result.Revision || len(replay.Keys) != 0 {
		t.Fatal("renewal receipt", err)
	}
	if _, err := h.licensing.Apply(h.seller, pending); err == nil {
		t.Fatal("old review authorized another renewal")
	}
	if current := h.license(t, active.ID); current.ExpiresAt != paid.ExpiresAt {
		t.Fatal("duplicate renewal")
	}
	// Device identities are paused after restore. Use a *freshly* admitted device to
	// isolate commercial entitlement checks from old session and device checks.
	for i, k := range keys[:2] {
		fresh := h.terminal(t, []string{"新终端甲", "新终端乙"}[i])
		if _, err := h.activateKey(ctx, fresh.subject, fresh.claim(k.Key)); !errors.Is(err, access.ErrDenied) {
			t.Errorf("revoked key usable after restoring old snapshot (previously active=%t): %v", k.ID == active.ID, err)
		}
	}
	// Simulate the operator clearing only the independently verified entry.
	current := h.license(t, legitimate.ID)
	if current.State != "revoked" {
		t.Fatal("usable before explicit review")
	}
	released := h.alter(t, current, "restore", 0)
	if released.State != "active" || released.ActivatedAt != legitimate.ActivatedAt || released.ExpiresAt != legitimate.ExpiresAt ||
		!reflect.DeepEqual(legitimate.Terms, released.Terms) || h.license(t, active.ID).State != "revoked" || h.license(t, unused.ID).State != "revoked" {
		t.Fatal("incorrect license release or changed term")
	}
	h.seats(t, legitimate.ID, 0)
	h.occupy(t, h.bidder(t, "复核后新登记", keys[6]))
	h.seats(t, legitimate.ID, 1)
}

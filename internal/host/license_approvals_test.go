package host

import (
	"crypto/rand"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestLicenseIssueRequiresIdentityAndBindsProduct(t *testing.T) {
	h := licenseFixture(t)
	_, observer, _ := h.operator(t, "observer", "licenses.read")
	for _, c := range []api.LicenseChange{h.issueChange(1), h.issueChange(3), h.cutover()} {
		if _, err := h.licensing.Review(observer, api.LicenseReview{Change: c}); !errors.Is(err, access.ErrDenied) {
			t.Fatal("read-only issue", err)
		}
		if _, err := h.licensing.Apply(h.seller, api.ApplyLicense{Change: c}); !errors.Is(err, access.ErrDenied) {
			t.Fatal("issue without ticket", err)
		}
	}
	bad := h.issueChange(1)
	bad.Terms.Entitlements = []string{"unknown"}
	if _, err := h.licensing.Review(h.seller, api.LicenseReview{Change: bad}); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("terms must be checked before credentials", err)
	}
	c := h.issueChange(2)
	if ticket, err := h.licensing.Review(h.seller, api.LicenseReview{Change: c}); !errors.Is(err, access.ErrDenied) || ticket.Token != "" {
		t.Fatal("issue without credentials", err)
	}
	ticket := h.command(t, h.seller, c)
	more := ticket
	more.Change.Count++
	if result, err := h.licensing.Apply(h.seller, more); !errors.Is(err, access.ErrConflict) || len(result.Keys) > 0 {
		t.Fatal("issued more than requested", err)
	}
	h.productA = h.submit(t, h.productA, api.ProductChange{Action: "rename", Name: "新名称"})
	if result, err := h.licensing.Apply(h.seller, ticket); !errors.Is(err, access.ErrConflict) || len(result.Keys) > 0 {
		t.Fatal("issue with stale product revision", err)
	}
	list, err := h.licensing.Search(h.seller, api.LicenseQuery{ProductID: c.ProductID, Limit: 10})
	if err != nil || list.Total != 0 {
		t.Fatal("failed issue wrote records", err)
	}
	result := h.writeLicense(t, c)
	if len(result.Keys) != 2 {
		t.Fatal("batch size")
	}
	if _, err := h.licensing.Review(h.seller, api.LicenseReview{Change: c}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("repeated issue requested credentials", err)
	}
	receipt, err := h.licensing.Apply(h.seller, api.ApplyLicense{Change: c})
	if err != nil || !receipt.Repeated || !slices.Equal(receipt.IDs, result.IDs) || len(receipt.Keys) != 0 {
		t.Fatal("public receipt", err)
	}
}

func TestLicenseImpactScopeAndAudit(t *testing.T) {
	h := licenseFixture(t)
	v := h.license(t, h.writeLicense(t, h.issueChange(1)).IDs[0])
	renew := changeLicense(v, "renew", 300)
	_, actor, grant := h.operator(t, "clerk", "licenses.read", "licenses.renew")
	pending := h.command(t, actor, renew)
	if err := h.s.Withdraw(h.admin, withdraw(grant)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.licensing.Apply(actor, pending); !errors.Is(err, access.ErrDenied) {
		t.Fatal("withdrawn approval", err)
	}
	if _, err := h.licensing.Apply(h.seller, api.ApplyLicense{Change: renew}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("unconfirmed renewal", err)
	}
	cmd := h.command(t, h.seller, renew)
	altered := renew
	altered.Seconds++
	for _, swap := range []api.LicenseChange{altered, h.issueChange(1), h.cutover(), changeLicense(v, "shorten", 300), changeLicense(v, "revoke", 0)} {
		if out, err := h.licensing.Apply(h.seller, api.ApplyLicense{Change: swap, Token: cmd.Token}); err == nil || len(out.Keys) != 0 {
			t.Fatal("substituted command", swap.Action, err)
		}
	}
	for _, change := range []api.LicenseChange{
		{Action: "renew", ProductID: v.ProductID, ID: v.ID, Revision: v.Revision, RequestID: rand.Text(), Seconds: 1, Terms: &v.Terms},
		{Action: "revoke", ProductID: v.ProductID, ID: v.ID, Revision: v.Revision, RequestID: rand.Text(), Count: 1},
		{Action: "issue", ProductID: v.ProductID, RequestID: rand.Text(), Count: 1, Terms: &v.Terms, BindingID: "extra"},
		{Action: "transfer", ProductID: v.ProductID, ID: v.ID, Revision: v.Revision, RequestID: rand.Text(), Destination: "missing-binding"},
	} {
		if _, err := h.licensing.Review(h.seller, api.LicenseReview{Change: change}); !errors.Is(err, access.ErrInvalid) {
			t.Fatal("malformed change", change.Action, err)
		}
		if _, err := h.licensing.Apply(h.seller, api.ApplyLicense{Change: change, Token: cmd.Token}); !errors.Is(err, access.ErrInvalid) {
			t.Fatal("malformed submit", change.Action, err)
		}
	}
	h.fault(t, `CREATE TRIGGER fail_renew BEFORE INSERT ON audit_records WHEN NEW.action='licenses.renew' BEGIN SELECT RAISE(ABORT,'injected'); END;`)
	if _, err := h.licensing.Apply(h.seller, cmd); err == nil {
		t.Fatal("ignored audit failure")
	}
	if d := h.commercialDetail(t, v.ID); d.License.Revision != v.Revision || len(d.Events) != 1 {
		t.Fatal("partial renewal")
	}
	h.fault(t, "DROP TRIGGER fail_renew")
	if out, err := h.licensing.Apply(h.seller, cmd); err != nil || out.Repeated || out.Revision != v.Revision+1 {
		t.Fatal("transaction retry", err)
	}
	var n int
	if err := h.db.Read().QueryRowContext(t.Context(), `SELECT count(*) FROM audit_records
 WHERE space_id=? AND target=? AND action='licenses.renew' AND outcome='ok'`, h.space, v.ID).Scan(&n); err != nil || n != 1 {
		t.Fatal("missing renewal audit", n, err)
	}
	h.now = h.now.Add(24 * time.Hour)
	if _, err := h.licensing.Apply(h.seller, cmd); !errors.Is(err, access.ErrSession) {
		t.Fatal("expired session read receipt", err)
	}
}

func TestLicenseImpactTracksExpiryAndOccupiedSeats(t *testing.T) {
	h := licenseFixture(t)
	key := h.writeLicense(t, h.cutover()).Keys[0]
	v := h.license(t, key.ID)
	// No bindings: only a change in the actual access outcome can invalidate
	// the review. The commercial term stays active until the original expiry.
	shorten := changeLicense(v, "shorten", 3590)
	pending := h.command(t, h.seller, shorten)
	h.now = h.now.Add(10 * time.Second)
	if _, err := h.licensing.Apply(h.seller, pending); !errors.Is(err, access.ErrConflict) {
		t.Fatal("shortening now expires immediately", err)
	}
	user := h.bidder(t, "甲", key)
	v = h.license(t, key.ID)
	shorten = changeLicense(v, "shorten", 60)
	pending = h.command(t, h.seller, shorten)
	h.occupy(t, user)
	impact, err := h.licensing.Preview(h.seller, shorten)
	if err != nil || !slices.Equal(impact.Occupied, []string{user.claim.InstallationID}) || len(impact.Displaced) != 0 {
		t.Fatal("shorten must show continuous occupancy", err)
	}
	if _, err := h.licensing.Apply(h.seller, pending); !errors.Is(err, access.ErrConflict) {
		t.Fatal("occupied set changed after confirmation", err)
	}
	immediate := changeLicense(v, "shorten", 3600)
	impact, err = h.licensing.Preview(h.seller, immediate)
	if err != nil || impact.Next.State != "expired" || len(impact.Occupied) != 1 || !slices.Equal(impact.Displaced, impact.Occupied) {
		t.Fatal("missing seats for immediate expiry", err)
	}
	h.writeLicense(t, immediate)
	if got := h.seats(t, key.ID, 0); got.License.State != "expired" {
		t.Fatal("did not expire")
	}
}

func TestLicenseMFAOnlyWhenIssuing(t *testing.T) {
	h := licenseFixture(t)
	if err := h.s.ConfigureAuthenticator(h.keyFor(t, app.AuthenticatorKey)); err != nil {
		t.Fatal(err)
	}
	first := h.writeLicense(t, h.issueChange(1))
	v := h.license(t, first.IDs[0])
	factor, err := h.s.BeginAuthenticator(h.seller, operatorProof())
	if err != nil {
		t.Fatal(err)
	}
	code := func() string {
		t.Helper()
		otp, err := totp.GenerateCode(factor.Secret, h.now)
		if err != nil {
			t.Fatal("code generation")
		}
		return otp
	}
	if err := h.s.EnableAuthenticator(h.seller, api.ActivateAuthenticator{Code: code()}); err != nil {
		t.Fatal(err)
	}
	v = h.alter(t, v, "renew", 60)
	v = h.alter(t, v, "shorten", 60)
	v = h.alter(t, v, "revoke", 0)
	v = h.alter(t, v, "restore", 0)
	if v.State != "inactive" || v.Terms.DurationSeconds != 3600 {
		t.Fatal("unintended activation")
	}
	review := api.LicenseReview{Change: h.cutover(), Proof: operatorProof()}
	if ticket, err := h.licensing.Review(h.seller, review); !errors.Is(err, access.ErrDenied) || ticket.Token != "" {
		t.Fatal("cutover without MFA", err)
	}
	h.now = h.now.Add(30 * time.Second)
	review.Proof.Code = code()
	ticket, err := h.licensing.Review(h.seller, review)
	if err != nil {
		t.Fatal(err)
	}
	if another, err := h.licensing.Review(h.seller, review); !errors.Is(err, access.ErrDenied) || another.Token != "" {
		t.Fatal("reused code", err)
	}
	if out, err := h.licensing.Apply(h.seller, api.ApplyLicense{Change: review.Change, Token: ticket.Token}); err != nil || len(out.Keys) != 1 {
		t.Fatal("verified cutover", err)
	}
}

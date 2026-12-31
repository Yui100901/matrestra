package host

import (
	"errors"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func calendarLab(t *testing.T) *licenseLab {
	t.Helper()
	h := licenseFixture(t)
	h.now = time.Date(h.now.Year()+1, time.January, 31, 23, 59, 57, 123000000, time.FixedZone("UTC+08", 8*3600))
	h.manager = mustLogin(t, h.s, "east", "publisher", operatorProof().Password)
	h.seller = mustLogin(t, h.s, "east", "issuer", operatorProof().Password)
	return h
}

func monthChange(v api.License, action string, amount int64) api.LicenseChange {
	c := changeLicense(v, action, 0)
	c.Months = amount
	return c
}

func TestLicenseCalendarFromIssueToSeat(t *testing.T) {
	h := calendarLab(t)
	c := h.issueChange(2)
	c.Terms.DurationSeconds, c.Terms.DurationMonths = 0, 1
	result := h.writeLicense(t, c)
	if len(result.Keys) != 2 {
		t.Fatal("monthly batch")
	}
	replay, err := h.licensing.Apply(h.seller, api.ApplyLicense{Change: c})
	if err != nil || !replay.Repeated || len(replay.Keys) != 0 {
		t.Fatal("issue receipt", err)
	}
	c.Terms.DurationMonths++
	if _, err := h.licensing.Apply(h.seller, api.ApplyLicense{Change: c}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("reused request with new months", err)
	}
	key := result.Keys[0]
	page, err := h.licensing.Search(h.seller, api.LicenseQuery{ProductID: c.ProductID, Limit: 2})
	if err != nil || len(page.Items) != 2 || page.Items[0].Terms.DurationMonths != 1 || page.Items[1].Terms.DurationMonths != 1 {
		t.Fatal("pending months missing from list", err)
	}
	v := h.license(t, key.ID)
	if _, err := h.licensing.Preview(h.seller, changeLicense(v, "renew", 60)); !errors.Is(err, access.ErrConflict) {
		t.Fatal("mixed units before activation", err)
	}
	h.writeLicense(t, monthChange(v, "renew", 2))
	v = h.license(t, key.ID)
	if v.Terms.DurationMonths != 3 || v.Terms.DurationSeconds != 0 || v.ActivatedAt != 0 || v.ExpiresAt != 0 {
		t.Fatal("pending renewal", v)
	}
	h.writeLicense(t, monthChange(v, "shorten", 2))
	h.now = h.now.Add(time.Second)
	first := h.bidder(t, "甲", key)
	base := h.now
	feb := time.Date(base.Year(), time.March, 0, 23, 59, 58, 123000000, base.Location())
	before := h.seats(t, key.ID, 0)
	v = before.License
	if v.ExpiresAt != feb.UnixMilli() || v.ActivatedAt != base.UnixMilli() || v.Terms.DurationMonths != 0 ||
		v.Terms.DurationSeconds != int64(feb.Sub(base)/time.Second) || len(before.Events) != 4 || before.ActivationMonths != 1 {
		t.Fatal("activation did not resolve the actual calendar term", v)
	}
	for i, months := range []int64{1, 2, 2, 1} {
		if before.Events[i].DurationMonths != months {
			t.Fatal("missing monthly event", before.Events[i])
		}
	}
	h.now = h.now.Add(time.Millisecond)
	h.bidder(t, "乙", key)
	if d := h.seats(t, key.ID, 0); d.License.ExpiresAt != v.ExpiresAt || d.Events[0].DurationMonths != 0 {
		t.Fatal("second binding re-credited the calendar term")
	}
	if l := h.occupy(t, first); l.LicenseUntil != feb.UnixMilli() {
		t.Fatal("wrong lease deadline")
	}
	v = h.license(t, key.ID)
	renew := monthChange(v, "renew", 1)
	want := base.AddDate(0, 2, 0).UnixMilli()
	p, err := h.licensing.Preview(h.seller, renew)
	if err != nil || p.Next == nil || p.Next.ExpiresAt != want {
		t.Fatal("renewal preview lost month-end anchor", err)
	}
	cmd := h.command(t, h.seller, renew)
	other := cmd
	other.Change.Months = 2
	if _, err := h.licensing.Apply(h.seller, other); !errors.Is(err, access.ErrConflict) {
		t.Fatal("month count not bound to confirmation", err)
	}
	if _, err := h.licensing.Apply(h.seller, cmd); err != nil {
		t.Fatal("confirmed renewal", err)
	}
	if retry, err := h.licensing.Apply(h.seller, cmd); err != nil || !retry.Repeated {
		t.Fatal("renewal applied twice", err)
	}
	if after := h.seats(t, key.ID, 1); after.License.ExpiresAt != want || after.Events[0].DurationMonths != 1 {
		t.Fatal("renewal altered occupancy or drifted from preview")
	}
	h.writeLicense(t, monthChange(h.license(t, key.ID), "shorten", 2))
	if d := h.seats(t, key.ID, 0); d.License.ExpiresAt != h.now.UnixMilli() || d.License.State != "expired" {
		t.Fatal("immediate expiry")
	}
}

func TestLicenseCalendarReviewAcrossExpiryAndMidnight(t *testing.T) {
	h := calendarLab(t)
	issue := h.issueChange(1)
	issue.Terms.DurationSeconds = 1
	key := h.writeLicense(t, issue).Keys[0]
	h.bidder(t, "临界", key)
	v := h.license(t, key.ID)
	renew := monthChange(v, "renew", 1)
	cmd := h.command(t, h.seller, renew)
	h.now = h.now.Add(time.Second)
	if _, err := h.licensing.Apply(h.seller, cmd); !errors.Is(err, access.ErrConflict) {
		t.Fatal("accepted review across expiry", err)
	}
	cmd = h.command(t, h.seller, renew)
	h.now = h.now.Add(2 * time.Second)
	if _, err := h.licensing.Apply(h.seller, cmd); !errors.Is(err, access.ErrConflict) {
		t.Fatal("accepted new anniversary without another review", err)
	}
	cmd = h.command(t, h.seller, renew)
	h.now = h.now.Add(123 * time.Millisecond)
	if _, err := h.licensing.Apply(h.seller, cmd); err != nil {
		t.Fatal("expired monthly renewal", err)
	}
	next := h.license(t, key.ID)
	if next.ActivatedAt != v.ActivatedAt || next.ExpiresAt != h.now.AddDate(0, 1, 0).UnixMilli() || next.MonthAnchorDay != 1 {
		t.Fatal("expired renewal must start at the commit instant", next)
	}
}

func TestLicenseCalendarRejectsAmbiguousRequests(t *testing.T) {
	h := licenseFixture(t)
	bad := h.issueChange(1)
	bad.Terms.DurationMonths = 1
	old := h.cutover()
	old.Terms.DurationMonths = 1
	v := h.license(t, h.writeLicense(t, h.issueChange(1)).IDs[0])
	mixed := monthChange(v, "renew", 1)
	mixed.Seconds = 1
	for _, c := range []api.LicenseChange{bad, old, mixed, monthChange(v, "revoke", 1), monthChange(v, "renew", -1),
		monthChange(v, "renew", 0), monthChange(v, "shorten", 1201)} {
		if _, err := h.licensing.Preview(h.seller, c); !errors.Is(err, access.ErrInvalid) {
			t.Fatalf("unexpected %s request accepted: %v", c.Action, err)
		}
	}
}

func TestLicenseCalendarActivationBeyondRecentEvents(t *testing.T) {
	h := calendarLab(t)
	c := h.issueChange(1)
	c.Terms.DurationSeconds, c.Terms.DurationMonths = 0, 2
	key := h.writeLicense(t, c).Keys[0]
	h.bidder(t, "past", key)
	v := h.license(t, key.ID)
	for range 100 {
		v = h.alter(t, v, "renew", 1)
	}
	got := h.seats(t, key.ID, 0)
	if len(got.Events) != 100 || got.ActivationMonths != 2 || got.Events[99].Action != "licenses.renew" {
		t.Fatal("lost initial calendar term", got.ActivationMonths)
	}
}

package host

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/licenses/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type bidder struct {
	x     installedClient
	claim contract.Claim
}

func (h *licenseLab) bidder(t *testing.T, name string, key api.IssuedKey) bidder {
	t.Helper()
	x := h.terminal(t, name)
	b, err := h.activateKey(t.Context(), x.subject, x.claim(key.Key))
	if err != nil {
		t.Fatal("binding", err)
	}
	return bidder{x, contract.Claim{InstallationID: x.installation.ID, ReleaseID: x.installation.ReleaseID, BindingID: b.BindingID, BindingGeneration: b.Generation}}
}

func (h *licenseLab) heartbeat(ctx context.Context, b bidder, grace bool) (contract.Lease, error) {
	var lease contract.Lease
	err := h.db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var err error
		lease, err = h.licensing.Heartbeat(ctx, tx, b.x.subject, b.claim, grace)
		return err
	})
	if err != nil {
		return contract.Lease{}, err
	}
	return lease, nil
}

func (h *licenseLab) occupy(t *testing.T, b bidder) contract.Lease {
	t.Helper()
	lease, err := h.heartbeat(t.Context(), b, true)
	if err != nil {
		t.Fatal(err)
	}
	return lease
}
func (h *licenseLab) seats(t *testing.T, id string, want int) api.LicenseDetail {
	t.Helper()
	view := h.commercialDetail(t, id)
	var count int
	if err := h.db.Read().QueryRowContext(t.Context(), `SELECT count(*) FROM license_leases
 WHERE space_id=? AND license_id=? AND refreshed_at<=? AND expires_at>?`, h.space, id, h.now.UnixMilli(), h.now.UnixMilli()).Scan(&count); err != nil {
		t.Fatal(err)
	}
	shown := 0
	for _, b := range view.Bindings {
		if b.SeatUntil > view.AsOf {
			shown++
		}
	}
	if count != want || shown != count || view.Occupied != count {
		t.Fatalf("want %d seats, database %d, detail %d, flags %d", want, count, view.Occupied, shown)
	}
	page, err := h.licensing.Search(h.seller, api.LicenseQuery{ProductID: view.License.ProductID, Match: id, Limit: 1})
	if err != nil || len(page.Items) != 1 || page.AsOf != view.AsOf || page.Items[0].Occupied != view.Occupied || page.Items[0].Bound != len(view.Bindings) {
		t.Fatalf("seat and binding summary disagrees with detail, page=%+v err=%v", page, err)
	}
	return view
}

func (h *licenseLab) fault(t *testing.T, stmt string) {
	t.Helper()
	if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, stmt)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestSeatsSimultaneousAndRestart(t *testing.T) {
	h := licenseFixture(t)
	ctx := t.Context()
	key := h.writeLicense(t, h.issueChange(1)).Keys[0]
	clients := []bidder{h.bidder(t, "甲", key), h.bidder(t, "乙", key), h.bidder(t, "丙", key)}
	before := h.seats(t, key.ID, 0)
	if len(before.Bindings) != 3 || !before.Bindings[0].Online {
		t.Fatal("connection or activation occupied a seat")
	}
	start := make(chan struct{})
	var wg sync.WaitGroup
	var results [3]error
	for i, b := range clients {
		wg.Go(func() { <-start; _, results[i] = h.heartbeat(ctx, b, false) })
	}
	close(start)
	wg.Wait()
	loser := -1
	for i, err := range results {
		if err == nil {
			continue
		}
		if !errors.Is(err, contract.ErrSeats) || loser != -1 {
			t.Fatal("unexpected loss", err)
		}
		loser = i
	}
	if loser == -1 {
		t.Fatal("oversold")
	}
	h.seats(t, key.ID, 2)
	h.reopen()
	h.s = newAccounts(t, h.lab)
	h.attach()
	h.attachLicense(t)
	h.seats(t, key.ID, 2)
	h.now = h.now.Add(120*time.Second - time.Millisecond)
	if _, err := h.heartbeat(ctx, clients[loser], false); !errors.Is(err, contract.ErrSeats) {
		t.Fatal("early vacancy", err)
	}
	h.now = h.now.Add(time.Millisecond)
	h.seats(t, key.ID, 0)
	got := h.occupy(t, clients[loser])
	if got.StartedAt != h.now.UnixMilli() || got.GraceUntil != 0 {
		t.Fatal("fresh start or default grace")
	}
	h.seats(t, key.ID, 1)
	if err := h.db.Write(ctx, expireRestored(h.bundles)); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := h.db.Read().QueryRowContext(ctx, "SELECT count(*) FROM license_leases").Scan(&n); err != nil || n != 0 {
		t.Fatal("restored leases", err)
	}
}

func TestSeatsDowngradeByContinuousStart(t *testing.T) {
	h := licenseFixture(t)
	issue := h.issueChange(1)
	issue.Terms.SeatLimit = 0
	key := h.writeLicense(t, issue).Keys[0]
	a, b, c := h.bidder(t, "甲", key), h.bidder(t, "乙", key), h.bidder(t, "丙", key)
	first := h.occupy(t, a)
	h.now = h.now.Add(time.Second)
	h.occupy(t, b)
	h.now = h.now.Add(time.Second)
	h.occupy(t, c)
	h.now = h.now.Add(time.Minute)
	v := h.seats(t, key.ID, 3).License
	lower := changeLicense(v, "limits", 0)
	lower.Limits = &api.LicenseLimits{BindingLimit: 3, SeatLimit: 2}
	impact, err := h.licensing.Preview(h.seller, lower)
	if err != nil || !slices.Equal(impact.Displaced, []string{c.claim.InstallationID}) {
		t.Fatal("wrong preview", err)
	}
	cmd := h.command(t, h.seller, lower)
	if lease := h.occupy(t, a); lease.StartedAt != first.StartedAt || lease.RefreshedAt != h.now.UnixMilli() {
		t.Fatal("refresh lost continuous age")
	}
	h.fault(t, `CREATE TRIGGER fail_recall BEFORE DELETE ON license_leases BEGIN SELECT RAISE(ABORT,'injected'); END;`)
	if _, err = h.licensing.Apply(h.seller, cmd); err == nil {
		t.Fatal("lost recall ignored")
	}
	if got := h.seats(t, key.ID, 3); got.License.Terms.SeatLimit != 0 {
		t.Fatal("partial downgrade")
	}
	h.fault(t, "DROP TRIGGER fail_recall")
	if _, err = h.licensing.Apply(h.seller, cmd); err != nil {
		t.Fatal("retry", err)
	}
	h.seats(t, key.ID, 2)
	if _, err = h.heartbeat(t.Context(), c, false); !errors.Is(err, contract.ErrSeats) {
		t.Fatal("newest holder retained", err)
	}
	h.occupy(t, b)
	h.occupy(t, a)
	h.seats(t, key.ID, 2)
	h.activate(t, "licenses", false)
	h.activate(t, "licenses", true)
	h.seats(t, key.ID, 0)
}

func TestSeatsCommitAndCommercialDeadline(t *testing.T) {
	h := licenseFixture(t)
	ctx := t.Context()
	h.productA = h.submit(t, h.productA, api.ProductChange{Action: "policy", Grace: true, Features: sampleFeatures()})
	key := h.writeLicense(t, h.issueChange(1)).Keys[0]
	a := h.bidder(t, "甲", key)
	h.fault(t, `CREATE TRIGGER fail_seat BEFORE INSERT ON license_leases BEGIN SELECT RAISE(ABORT,'injected'); END;`)
	if _, err := h.heartbeat(ctx, a, true); err == nil {
		t.Fatal("uncommitted first seat")
	}
	h.seats(t, key.ID, 0)
	h.fault(t, "DROP TRIGGER fail_seat")
	plain, err := h.heartbeat(ctx, a, false)
	if err != nil || plain.GraceUntil != 0 {
		t.Fatal("one-sided grace", err)
	}
	first := h.occupy(t, a)
	if first.ExpiresAt != h.now.Add(120*time.Second).UnixMilli() || first.GraceUntil != first.ExpiresAt || len(first.Local) != 1 || first.Local[0].Key != "edit" {
		t.Fatal("lease window or allowed local features")
	}
	h.now = h.now.Add(time.Minute)
	h.fault(t, `CREATE TRIGGER fail_refresh BEFORE UPDATE ON license_leases BEGIN SELECT RAISE(ABORT,'injected'); END;`)
	if _, err := h.heartbeat(ctx, a, true); err == nil {
		t.Fatal("uncommitted refresh")
	}
	if d := h.seats(t, key.ID, 1); d.Bindings[0].SeatUntil != first.ExpiresAt {
		t.Fatal("seat refreshed on failure")
	}
	h.fault(t, "DROP TRIGGER fail_refresh")
	bad := a
	bad.claim.BindingGeneration++
	if _, err := h.heartbeat(ctx, bad, true); !errors.Is(err, access.ErrDenied) {
		t.Fatal("bad generation", err)
	}
	v := h.alter(t, h.license(t, key.ID), "shorten", 3510)
	if d := h.seats(t, key.ID, 1); d.Bindings[0].GraceUntil != v.ExpiresAt || d.Bindings[0].SeatUntil != v.ExpiresAt {
		t.Fatal("unclipped seat or grace")
	}
	if got := h.occupy(t, a); got.ExpiresAt != v.ExpiresAt || got.GraceUntil != v.ExpiresAt {
		t.Fatal("renewal over expiry")
	}
	h.now = time.UnixMilli(v.ExpiresAt)
	h.seats(t, key.ID, 0)
	if _, err := h.heartbeat(ctx, a, true); !errors.Is(err, access.ErrDenied) {
		t.Fatal("inclusive deadline", err)
	}
	h.alter(t, v, "renew", 600)
	h.seats(t, key.ID, 0)
	if l := h.occupy(t, a); l.StartedAt != h.now.UnixMilli() {
		t.Fatal("old lease revived")
	}
	h.alter(t, h.license(t, key.ID), "revoke", 0)
	h.seats(t, key.ID, 0)
	if _, err := h.heartbeat(ctx, a, true); !errors.Is(err, access.ErrDenied) {
		t.Fatal("revoked seat returned", err)
	}
}

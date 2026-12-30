//go:build license || complete

package host

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestSeatsDowngradeAcrossClockRollback(t *testing.T) {
	h := licenseFixture(t)
	key := h.writeLicense(t, h.issueChange(1)).Keys[0]
	a, b := h.bidder(t, "甲", key), h.bidder(t, "乙", key)
	h.occupy(t, a)
	h.now = h.now.Add(10 * time.Second)
	h.occupy(t, b)
	v := h.seats(t, key.ID, 2).License
	lower := changeLicense(v, "limits", 0)
	lower.Limits = &api.LicenseLimits{BindingLimit: 3, SeatLimit: 1}
	pending := h.command(t, h.seller, lower)
	h.now = h.now.Add(10 * time.Second)
	h.occupy(t, a)

	// After a backward clock step A's refresh is ahead of the server.
	// The read-only view must not grant that seat, but it still reserves
	// capacity. Ranking just B would silently evict the wrong holder.
	h.now = h.now.Add(-5 * time.Second)
	h.seats(t, key.ID, 1)
	if _, err := h.licensing.Preview(h.seller, lower); !errors.Is(err, access.ErrConflict) {
		t.Fatal("preview ignored a future refresh", err)
	}
	// The shortened deadline would fall between the rolled-back clock
	// and A's refresh. SQLite must not see an impossible lease interval.
	shorter := changeLicense(v, "shorten", v.Terms.DurationSeconds-17)
	if _, err := h.licensing.Preview(h.seller, shorter); !errors.Is(err, access.ErrConflict) {
		t.Fatal("unsafe lease truncation", err)
	}
	if _, err := h.licensing.Preview(h.seller, changeLicense(v, "revoke", 0)); err != nil {
		t.Fatal("clock rollback blocked revocation", err)
	}
	if _, err := h.licensing.Apply(h.seller, pending); !errors.Is(err, access.ErrConflict) {
		t.Fatal("applied an unsafe seat limit", err)
	}
	h.now = h.now.Add(5 * time.Second)
	if h.seats(t, key.ID, 2).License.Terms.SeatLimit != 2 {
		t.Fatal("rollback changed the quota")
	}
	impact, err := h.licensing.Preview(h.seller, lower)
	if err != nil || !slices.Equal(impact.Displaced, []string{b.claim.InstallationID}) {
		t.Fatal("incorrect preview after clock recovery", err)
	}
	h.writeLicense(t, lower)
	for _, binding := range h.seats(t, key.ID, 1).Bindings {
		if (binding.SeatUntil > 0) != (binding.ID == a.claim.BindingID) {
			t.Fatal("displacement did not match review")
		}
	}
}

func TestSeatsLiveHooksAndStaleReview(t *testing.T) {
	h := licenseFixture(t)
	h.products = productService(h.runtime())
	h.attachLicense(t)
	key := h.writeLicense(t, h.issueChange(1)).Keys[0]
	a, b := h.bidder(t, "甲", key), h.bidder(t, "乙", key)
	if b.claim.BindingID < a.claim.BindingID {
		a, b = b, a
	}
	// Both start at the same millisecond. The binding ID breaks the tie.
	h.occupy(t, b)
	h.occupy(t, a)
	lower := changeLicense(h.seats(t, key.ID, 2).License, "limits", 0)
	lower.Limits = &api.LicenseLimits{BindingLimit: 3, SeatLimit: 1}
	impact, err := h.licensing.Preview(h.seller, lower)
	if err != nil || !slices.Equal(impact.Displaced, []string{b.claim.InstallationID}) {
		t.Fatal("unstable tie-break", err)
	}
	cmd := h.command(t, h.seller, lower)
	d, err := deviceService(t.Context(), h.runtime(), h.key)
	if err != nil {
		t.Fatal(err)
	}
	live := a.x.client.h.currentDevice(t)
	applyDevice(t, d, h.manager, deviceChange(live.Node, live.Revision, "offline"))
	h.seats(t, key.ID, 1)
	if _, err = h.licensing.Apply(h.seller, cmd); err == nil {
		t.Fatal("outdated set of displaced installations accepted")
	}
	if d := h.seats(t, key.ID, 1); d.License.Terms.SeatLimit != 2 {
		t.Fatal("stale change persisted")
	}
	if _, err = h.heartbeat(t.Context(), a, false); !errors.Is(err, access.ErrDenied) {
		t.Fatal("kicked session", err)
	}
	h.productA = h.submit(t, h.productA, api.ProductChange{Action: "disable", ReleaseID: h.releaseA})
	h.seats(t, key.ID, 0)
	if _, err = h.heartbeat(t.Context(), b, false); !errors.Is(err, access.ErrDenied) {
		t.Fatal("disabled release", err)
	}
	h.productA = h.submit(t, h.productA, api.ProductChange{Action: "restore", ReleaseID: h.releaseA})
	h.seats(t, key.ID, 0)
	h.occupy(t, b)
	h.productA = h.submit(t, h.productA, api.ProductChange{Action: "minimum", ReleaseID: h.releaseA})
	h.seats(t, key.ID, 1)
	p, next := h.release(t, h.productA, "3.0")
	h.productA = h.submit(t, p, api.ProductChange{Action: "minimum", ReleaseID: next})
	h.seats(t, key.ID, 0)
}

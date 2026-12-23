//go:build license || complete

package host

import (
	"errors"
	"slices"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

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

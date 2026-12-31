package host

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/licenses/contract"
	products "github.com/Yui100901/matrestra/internal/modules/products/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestLicenseOccupancyAcrossPages(t *testing.T) {
	h := licenseFixture(t)
	initial := h.issueChange(1)
	initial.Terms.SeatLimit = 1
	first := h.writeLicense(t, initial).Keys[0]
	a := h.bidder(t, "共用节点", first)
	h.occupy(t, a)
	h.bidder(t, "仅绑定", first)
	h.now = h.now.Add(time.Second)
	h.writeLicense(t, h.issueChange(129))
	// The same live node occupies an unlimited second product as well.
	other, release := h.release(t, h.product(t, "另一个产品"), "1.0")
	other = h.submit(t, other, api.ProductChange{Action: "policy", Features: sampleFeatures()})
	x := a.x
	other, x.installation = h.install(t, other, release, x.subject.DeviceID)
	c := h.issueChange(1)
	c.ProductID, c.Terms.SeatLimit = other.ID, 0
	second := h.writeLicense(t, c).Keys[0]
	b, err := h.activateKey(t.Context(), x.subject, x.claim(second.Key))
	if err != nil {
		t.Fatal(err)
	}
	h.occupy(t, bidder{x, contract.Claim{InstallationID: x.installation.ID, ReleaseID: release, BindingID: b.BindingID, BindingGeneration: b.Generation}})

	person, ctx := h.account(t, "occupancyreader")
	grant := h.bind(t, person, h.builtin(t, "license_operator"), products.Scope(h.productA.ID))
	search := func(actor context.Context, q api.LicenseQuery, total int, want api.LicenseOccupancy) api.LicensePage {
		t.Helper()
		q.Overview = true
		page, err := h.licensing.Search(actor, q)
		if err != nil || page.Total != total || page.Overview == nil || *page.Overview != want {
			t.Fatalf("count=%d overview=%+v err=%v", page.Total, page.Overview, err)
		}
		q.Overview = false
		normal, err := h.licensing.Search(actor, q)
		if err != nil || normal.Overview != nil || normal.Total != total || !reflect.DeepEqual(normal.Items, page.Items) {
			t.Fatal("overview changed the page", err)
		}
		return page
	}
	all := api.LicenseQuery{AllProducts: true, Limit: 3}
	combined := api.LicenseOccupancy{Nodes: 1, Occupied: 2, Bound: 3, Full: 1}
	limited := api.LicenseOccupancy{Nodes: 1, Occupied: 1, Bound: 2, Full: 1}
	search(h.seller, all, 131, combined)
	search(ctx, all, 130, limited)
	all.Offset = 128
	tail := search(h.seller, all, 131, combined)
	if len(tail.Items) != 3 || tail.Items[2].ID != first.ID || tail.Items[2].Occupied != 1 {
		t.Fatal("batch boundary or last seat missing")
	}
	all.Offset = 132
	search(ctx, all, 130, limited)
	all.Offset, all.State = 0, "inactive"
	search(h.seller, all, 129, api.LicenseOccupancy{})
	all.State, all.Match = "active", second.ID
	search(ctx, all, 0, api.LicenseOccupancy{})
	search(h.seller, all, 1, api.LicenseOccupancy{Nodes: 1, Occupied: 1, Bound: 1})
	q := api.LicenseQuery{ProductID: h.productA.ID, Limit: 1, Match: first.ID, Overview: true}
	search(ctx, q, 1, limited)
	h.now = h.now.Add(120 * time.Second)
	search(ctx, q, 1, api.LicenseOccupancy{Bound: 2})
	if err := h.s.Withdraw(h.admin, withdraw(grant)); err != nil {
		t.Fatal(err)
	}
	if page, err := h.licensing.Search(ctx, q); !errors.Is(err, access.ErrDenied) || page.Overview != nil {
		t.Fatal("revoked overview", err)
	}
	q.Archived = true
	if _, err := h.licensing.Search(h.seller, q); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("archived occupancy", err)
	}
}

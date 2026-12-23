package app

import (
	"testing"

	"github.com/Yui100901/matrestra/api"
	identity "github.com/Yui100901/matrestra/internal/modules/identity/contract"
	"github.com/Yui100901/matrestra/internal/modules/products/contract"
)

func TestSingleGrantAndSeatBoundary(t *testing.T) {
	d := identity.Subject{Space: "a", NodeID: "host", DeviceID: "device", KeyVersion: 2, Generation: 9, SessionID: "session", IdleUntil: 500}
	i := api.Installation{ID: "i", ProductID: "p", ReleaseID: "v", DeviceID: "device", NodeID: "host", State: "active", Revision: 1}
	x := contract.Software{Installation: i, Product: api.Product{ID: "p", State: "active", Features: []api.ProductFeature{
		{Key: "control", Label: "发布", Capability: 3, Access: "licensed", Entitlement: "editor", SeatMode: "seat", HighRisk: true},
		{Key: "export", Label: "导出", Capability: 1, Access: "licensed", Entitlement: "editor", SeatMode: "binding"},
	}}, Release: api.Release{ID: "v", ProductID: "p", State: "published"}}
	g := contract.Grant{Space: "a", ProductID: "p", InstallationID: "i", DeviceID: "device", KeyVersion: 2, Generation: 9, ReleaseID: "v", InstallationRevision: 1, ExpiresAt: 400, SeatUntil: 300, Entitlements: []string{"editor"}}
	if !allows(d, x, "control", 3, 299, &g) || allows(d, x, "control", 3, 300, &g) || !allows(d, x, "export", 1, 300, &g) || allows(d, x, "export", 1, 400, &g) || allows(d, x, "control", 3, 299, nil) {
		t.Fatal("binding and seat boundaries")
	}
	for _, mutate := range []func(*contract.Grant){
		func(v *contract.Grant) { v.Space = "b" }, func(v *contract.Grant) { v.ProductID = "q" },
		func(v *contract.Grant) { v.InstallationID = "other" }, func(v *contract.Grant) { v.DeviceID = "other" },
		func(v *contract.Grant) { v.KeyVersion++ }, func(v *contract.Grant) { v.Generation-- },
		func(v *contract.Grant) { v.ReleaseID = "older" }, func(v *contract.Grant) { v.InstallationRevision++ },
		func(v *contract.Grant) { v.Entitlements = nil }, func(v *contract.Grant) { v.Entitlements = []string{"viewer"} },
		func(v *contract.Grant) { v.ExpiresAt = 299 },
	} {
		bad := g
		mutate(&bad)
		if allows(d, x, "control", 3, 299, &bad) {
			t.Fatal("inapplicable grant used")
		}
	}
	d.IdleUntil = 299
	if allows(d, x, "control", 3, 299, &g) {
		t.Fatal("expired identity")
	}
}

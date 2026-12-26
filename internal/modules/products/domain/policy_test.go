package domain

import (
	"testing"

	"github.com/Yui100901/matrestra/api"
)

func TestPublicationOrderAndExplicitFeatures(t *testing.T) {
	p := api.Product{ID: "p", Minimum: "two", State: "active"}
	floor := api.Release{ID: "two", ProductID: "p", Label: "2.0", PublishedAt: 200, Order: 2, State: "published"}
	v := api.Release{ID: "maintenance", ProductID: "p", Label: "1.9", PublishedAt: 200, Order: 3, State: "published"}
	if !Supported(p, floor, floor) || !Supported(p, v, floor) {
		t.Fatal("same millisecond publication order")
	}
	for _, state := range []string{"draft", "scheduled", "disabled", "deprecated"} {
		v.State = state
		if Supported(p, v, floor) {
			t.Fatal(state)
		}
	}
	v.State = "published"
	v.Order = 1
	if Supported(p, v, floor) {
		t.Fatal("below minimum")
	}
	v.Order = 4
	v.PublishedAt = 199
	if Supported(p, v, floor) {
		t.Fatal("earlier date wins over sequence")
	}
	v.PublishedAt = 201
	if !Supported(p, v, floor) {
		t.Fatal("later maintenance release")
	}
	floor.ProductID = "other"
	if Supported(p, v, floor) {
		t.Fatal("other product")
	}
	f := api.ProductFeature{Key: "edit", Label: "编辑", Access: "licensed", Capability: 1, Entitlement: "edit", SeatMode: "seat", Local: true}
	if !Features([]api.ProductFeature{f}) || Features(nil) || Features([]api.ProductFeature{f, f}) {
		t.Fatal("policy validation")
	}
	for _, change := range []func(*api.ProductFeature){
		func(v *api.ProductFeature) { v.Access = "free" }, func(v *api.ProductFeature) { v.HighRisk = true },
		func(v *api.ProductFeature) { v.SeatMode = "" }, func(v *api.ProductFeature) { v.Entitlement = "" },
		func(v *api.ProductFeature) { v.Capability = 0 }, func(v *api.ProductFeature) { v.Key = "*" },
	} {
		invalid := f
		change(&invalid)
		if Features([]api.ProductFeature{invalid}) {
			t.Fatal("incomplete or ambiguous policy", invalid)
		}
	}
}

func TestExpandsAccess(t *testing.T) {
	old := api.ProductFeature{Key: "f", Label: "绘图", Access: "licensed", Capability: 1, Entitlement: "pro", SeatMode: "seat", HighRisk: true}
	p := api.Product{Features: []api.ProductFeature{old}}
	if ExpandsAccess(p, nil, false) || ExpandsAccess(p, []api.ProductFeature{old}, false) ||
		!ExpandsAccess(p, nil, true) || !ExpandsAccess(api.Product{}, p.Features, false) {
		t.Fatal("removal, unchanged, new grace or new feature")
	}
	for _, change := range []func(*api.ProductFeature){
		func(v *api.ProductFeature) { v.Capability++ },
		func(v *api.ProductFeature) { v.Entitlement = "basic" },
		func(v *api.ProductFeature) { v.SeatMode = "binding" },
		func(v *api.ProductFeature) { v.Access, v.Entitlement, v.SeatMode = "free", "", "" },
		func(v *api.ProductFeature) { v.HighRisk = false },
	} {
		next := old
		change(&next)
		if !ExpandsAccess(p, []api.ProductFeature{next}, false) {
			t.Fatal("unverified grant", next)
		}
	}
	next := old
	next.Label = "新显示名"
	if ExpandsAccess(p, []api.ProductFeature{next}, false) {
		t.Fatal("label change")
	}
	next.HighRisk = false
	p.Features[0] = next
	next.Local = true
	if !ExpandsAccess(p, []api.ProductFeature{next}, false) {
		t.Fatal("offline feature")
	}
}

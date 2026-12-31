package host

import (
	"errors"
	"slices"
	"testing"

	"github.com/Yui100901/matrestra/api"
	products "github.com/Yui100901/matrestra/internal/modules/products/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestLicenseEntitlementsScopeAndPolicy(t *testing.T) {
	h := licenseFixture(t)
	req := h.issueChange(1)
	req.Terms.DurationMonths, req.Terms.DurationSeconds = 2, 0
	key := h.writeLicense(t, req).Keys[0]
	v := h.license(t, key.ID)
	member, editor := h.account(t, "editor")
	grant := h.bind(t, member, h.create(t, "调整权益", "licenses.read", "licenses.entitlements"), products.Scope(v.ProductID))
	change := changeLicense(v, "entitlements", 0)
	change.Entitlements = []string{"pro", "control"}
	// The issuer fixture has all pre-existing license points, including
	// limits and renewal. Existing roles do not inherit this new point.
	if _, err := h.licensing.Preview(h.seller, change); !errors.Is(err, access.ErrDenied) {
		t.Fatal("issuer inherited a new permission", err)
	}
	foreign := change
	foreign.ProductID = h.product(t, "独立产品").ID
	if _, err := h.licensing.Preview(editor, foreign); !errors.Is(err, access.ErrDenied) {
		t.Fatal("foreign product", err)
	}
	for _, keys := range [][]string{nil, {}, {"pro"}, {"pro", "pro"}, {"*"}, {"status"}, {"other"}, {""}, make([]string, 129)} {
		bad := change
		bad.Entitlements = keys
		if _, err := h.licensing.Preview(editor, bad); err == nil {
			t.Fatal("accepted empty, unchanged, undeclared or duplicated entitlements")
		}
	}
	for _, bad := range []api.LicenseChange{
		{Action: "renew", Seconds: 10, Entitlements: []string{"control"}},
		{Action: "entitlements", Seconds: 10, Entitlements: []string{"control"}},
		{Action: "entitlements", Entitlements: []string{"control"}, Limits: &api.LicenseLimits{}},
	} {
		bad.ID, bad.ProductID, bad.Revision, bad.RequestID = change.ID, change.ProductID, change.Revision, change.RequestID
		if _, err := h.licensing.Preview(editor, bad); !errors.Is(err, access.ErrInvalid) {
			t.Fatal("mixed payload", bad.Action, err)
		}
	}
	apply := h.command(t, editor, change)
	tamper := apply
	tamper.Change.Entitlements = []string{"control"}
	if _, err := h.licensing.Apply(editor, tamper); err == nil {
		t.Fatal("used confirmation for another selection")
	}
	apply = h.command(t, editor, change)
	h.productA = h.submit(t, h.productA, api.ProductChange{Action: "rename", Name: "已修改产品"})
	if _, err := h.licensing.Apply(editor, apply); err == nil {
		t.Fatal("accepted stale product revision")
	}
	apply = h.command(t, editor, change)
	applied, err := h.licensing.Apply(editor, apply)
	if err != nil || applied.Revision != v.Revision+1 || len(applied.Keys) != 0 {
		t.Fatal("update", err)
	}
	after := h.license(t, key.ID)
	if !slices.Equal(after.Terms.Entitlements, []string{"control", "pro"}) || after.State != "inactive" ||
		after.Terms.DurationMonths != 2 || after.ActivatedAt != 0 || after.ExpiresAt != 0 ||
		after.Terms.BindingLimit != v.Terms.BindingLimit || after.Terms.SeatLimit != v.Terms.SeatLimit {
		t.Fatal("adjustment changed contract or clock")
	}
	if r, err := h.licensing.Apply(editor, apply); err != nil || !r.Repeated || r.Revision != after.Revision {
		t.Fatal("no receipt", err)
	}
	if _, err := h.licensing.Apply(editor, tamper); !errors.Is(err, access.ErrConflict) {
		t.Fatal("reused request ID", err)
	}
	noChange := changeLicense(after, "entitlements", 0)
	noChange.Entitlements = []string{"pro", "control"}
	if _, err := h.licensing.Preview(editor, noChange); !errors.Is(err, access.ErrConflict) {
		t.Fatal("order-only change", err)
	}
	history, err := h.licensing.History(editor, api.LicenseHistoryQuery{
		LicenseRef: api.LicenseRef{ProductID: after.ProductID, ID: after.ID}, Action: "entitlements", Limit: 10})
	if err != nil || len(history.Events) != 1 || history.Events[0].Revision != after.Revision || history.Events[0].Action != "licenses.entitlements" {
		t.Fatal("history", err)
	}
	next := changeLicense(after, "entitlements", 0)
	next.Entitlements = []string{"pro"}
	pending := h.command(t, editor, next)
	if err := h.s.Withdraw(h.admin, withdraw(grant)); err != nil {
		t.Fatal(err)
	}
	for _, op := range []api.ApplyLicense{apply, pending} {
		if _, err := h.licensing.Apply(editor, op); !errors.Is(err, access.ErrDenied) {
			t.Fatal("withdrawn authority", err)
		}
	}
	if h.license(t, key.ID).Revision != after.Revision {
		t.Fatal("unexpected write")
	}
}

func TestLicenseEntitlementsRequireCurrentProduct(t *testing.T) {
	h := licenseFixture(t)
	_, editor, _ := h.operator(t, "editor", "licenses.read", "licenses.entitlements")
	v := h.license(t, h.writeLicense(t, h.issueChange(1)).IDs[0])
	change := changeLicense(v, "entitlements", 0)
	change.Entitlements = []string{"control"}
	apply := h.command(t, editor, change)
	h.productA = h.submit(t, h.productA, api.ProductChange{Action: "policy", Features: sampleFeatures()[:2]})
	if _, err := h.licensing.Apply(editor, apply); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("used retired feature", err)
	}
	h.productA = h.submit(t, h.productA, api.ProductChange{Action: "policy", Features: sampleFeatures()})
	for _, action := range []string{"revoke", "ban", "archive"} {
		v = h.alter(t, v, action, 0)
		change = changeLicense(v, "entitlements", 0)
		change.Entitlements = []string{"control"}
		if _, err := h.licensing.Preview(editor, change); !errors.Is(err, access.ErrConflict) {
			t.Fatal("edited inactive contract", action, err)
		}
	}
}

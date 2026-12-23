//go:build license || complete

package host

import (
	"crypto/rand"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/https"
	"github.com/Yui100901/matrestra/protocol/device"
)

// Exercise two real commercial installations sharing one device session.
// Their releases, grants and leases must remain independent even when the
// feature names and the commercial entitlement strings are identical.
func TestHTTPSIndependentProductsOnOneDevice(t *testing.T) {
	h := licenseFixture(t, https.Bundle)
	h.wireClock()
	h.products = productService(h.runtime())
	h.attachLicense(t)
	ctx := t.Context()
	send, _, _, _ := startChannel(t, h.roleLab)
	first := h.writeLicense(t, h.issueChange(1)).Keys[0]
	a := h.online(t, send, "共用节点", first)
	if _, err := a.Heartbeat(ctx, a.binding); err != nil {
		t.Fatal(err)
	}
	edit := device.Feature{Key: "edit", Capability: 2}
	if err := a.Authorize(ctx, a.binding, edit); err != nil {
		t.Fatal(err)
	}

	p, release := h.release(t, h.product(t, "独立安装"), "2.0")
	p = h.submit(t, p, api.ProductChange{Action: "policy", Features: sampleFeatures()})
	p, app := h.install(t, p, release, a.Identity().ID)
	ref := device.SoftwareRef{InstallationID: app.ID, ReleaseID: release}
	other := device.Binding{SoftwareRef: ref}
	expectRejection(t, a.Authorize(ctx, other, edit), device.BusinessDenied)
	other.BindingID, other.BindingGeneration = a.binding.BindingID, a.binding.BindingGeneration
	expectRejection(t, a.Authorize(ctx, other, edit), device.BusinessDenied)
	_, err := a.Heartbeat(ctx, other)
	expectRejection(t, err, device.BusinessDenied)
	_, err = a.Activate(ctx, device.Activation{SoftwareRef: ref, RequestID: rand.Text(), Key: first.Key})
	expectRejection(t, err, device.BusinessDenied)
	h.seats(t, first.ID, 1)

	issue := h.issueChange(1)
	issue.ProductID = p.ID
	second := h.writeLicense(t, issue).Keys[0]
	active, err := a.Activate(ctx, device.Activation{SoftwareRef: ref, RequestID: rand.Text(), Key: second.Key})
	if err != nil {
		t.Fatal(err)
	}
	b := active.Binding(ref)
	if _, err = a.Heartbeat(ctx, b); err != nil {
		t.Fatal(err)
	}
	if err = a.Authorize(ctx, b, edit); err != nil {
		t.Fatal(err)
	}
	p, draft := h.draft(t, p, "3.0")
	stale := b
	stale.ReleaseID = draft
	_, err = a.Heartbeat(ctx, stale)
	expectRejection(t, err, device.BusinessDenied)
	if err = a.Authorize(ctx, b, edit); err != nil {
		t.Fatal("draft affected published installation", err)
	}
	h.submit(t, p, api.ProductChange{Action: "deprecate", ReleaseID: release})
	_, err = a.Heartbeat(ctx, b)
	expectRejection(t, err, device.BusinessDenied)
	expectRejection(t, a.Authorize(ctx, b, edit), device.BusinessDenied)
	if err = a.Authorize(ctx, a.binding, edit); err != nil {
		t.Fatal("unrelated product lost access", err)
	}
	info, err := h.licensing.Detail(h.seller, api.LicenseRef{ProductID: p.ID, ID: second.ID})
	if err != nil || info.Occupied != 0 {
		t.Fatal("deprecated release still occupied", err)
	}
	h.seats(t, first.ID, 1)

	h.activate(t, "licenses", false)
	_, err = a.Heartbeat(ctx, a.binding)
	expectRejection(t, err, device.Unavailable)
	free := device.Binding{SoftwareRef: a.binding.SoftwareRef}
	if err = a.Authorize(ctx, free, device.Feature{Key: "status", Capability: 1}); err != nil {
		t.Fatal("free check needs commercial module", err)
	}
	expectRejection(t, a.Authorize(ctx, free, edit), device.BusinessDenied)
	h.activate(t, "licenses", true)
	h.seats(t, first.ID, 0)
	expectRejection(t, a.Authorize(ctx, a.binding, edit), device.BusinessDenied)
	if _, err = a.Heartbeat(ctx, a.binding); err != nil {
		t.Fatal(err)
	}
	h.seats(t, first.ID, 1)
}

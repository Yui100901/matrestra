//go:build license || complete

package host

import (
	"errors"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/internal/modules/https"
	products "github.com/Yui100901/matrestra/internal/modules/products/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/protocol/device"
)

func TestLicenseReconfirmHTTPS(t *testing.T) {
	h := licenseFixture(t, https.Bundle)
	advance := h.wireClock()
	ctx := t.Context()
	send, _, _, _ := startChannel(t, h.roleLab)
	keys := h.writeLicense(t, h.issueChange(2)).Keys
	operator, editor := h.account(t, "editor")
	grant := h.bind(t, operator, h.create(t, "要求重新激活", "licenses.read", "licenses.reconfirm"), products.Scope(h.productA.ID))
	key := keys[0]
	change := changeLicense(h.license(t, key.ID), "reconfirm", 0)
	if _, err := h.licensing.Preview(editor, change); !errors.Is(err, access.ErrConflict) {
		t.Fatal("unactivated license", err)
	}
	a := h.inviteClient(t, send, "正在使用")
	a.login(t)
	original := a.claim(key.Key)
	activated, err := a.Activate(ctx, original)
	if err != nil {
		t.Fatal(err)
	}
	first := wireSeat{a, activated.Binding(a.ref)}
	second := h.online(t, send, "未占席", key)
	other := h.online(t, send, "另一份许可", keys[1])
	if _, err = other.pulse(ctx, false); err != nil {
		t.Fatal(err)
	}
	before := h.seats(t, key.ID, 0)
	change = changeLicense(before.License, "reconfirm", 0)
	if _, err = h.licensing.Preview(h.seller, change); !errors.Is(err, access.ErrDenied) {
		t.Fatal("implicit grant", err)
	}
	foreign := change
	foreign.ProductID = h.product(t, "其他产品").ID
	if _, err = h.licensing.Preview(editor, foreign); !errors.Is(err, access.ErrDenied) {
		t.Fatal("other scope", err)
	}
	stale := h.command(t, editor, change)
	if _, err = first.pulse(ctx, false); err != nil {
		t.Fatal(err)
	}
	if _, err = h.licensing.Apply(editor, stale); err == nil {
		t.Fatal("accepted changed seat impact")
	}
	impact, err := h.licensing.Preview(editor, change)
	if err != nil || len(impact.Affected) != 2 || len(impact.Displaced) != 1 || impact.Displaced[0] != a.ref.InstallationID {
		t.Fatal("preview", err)
	}
	advance(time.Second)
	apply := h.command(t, editor, change)
	result, err := h.licensing.Apply(editor, apply)
	if err != nil {
		t.Fatal(err)
	}
	held := h.seats(t, key.ID, 0)
	if held.License.ExpiresAt != before.License.ExpiresAt || held.License.ActivatedAt != before.License.ActivatedAt ||
		held.License.Generation != before.License.Generation+1 || len(held.Bindings) != 2 {
		t.Fatal("changed contract")
	}
	for i, b := range held.Bindings {
		old := before.Bindings[i]
		if !b.ReactivationRequired || b.ID != old.ID || b.Generation != old.Generation+1 || b.BoundAt != old.BoundAt {
			t.Fatal("binding no longer reserved")
		}
	}
	if _, err = h.licensing.Preview(editor, changeLicense(held.License, "reconfirm", 0)); !errors.Is(err, access.ErrConflict) {
		t.Fatal("no new affected installation", err)
	}
	_, err = first.pulse(ctx, false)
	expectRejection(t, err, device.BusinessDenied)
	_, err = second.pulse(ctx, false)
	expectRejection(t, err, device.BusinessDenied)
	updated := first
	updated.binding.BindingGeneration++
	_, err = updated.pulse(ctx, false)
	expectRejection(t, err, device.BusinessDenied)
	_, err = first.Subscription(ctx, a.ref)
	expectRejection(t, err, device.BusinessDenied)
	_, err = a.Activate(ctx, original)
	expectRejection(t, err, device.BusinessDenied)
	if err = other.check(ctx, "edit", 2); err != nil {
		t.Fatal("collateral effect", err)
	}
	h.seats(t, keys[1].ID, 1)
	// An interrupted activation must leave the gate closed.
	h.inject(t, `CREATE TRIGGER fail_confirmation BEFORE INSERT ON license_activations BEGIN SELECT RAISE(ABORT,'test rollback'); END;`)
	fresh := a.claim(key.Key)
	_, err = a.Activate(ctx, fresh)
	expectRejection(t, err, device.Unavailable)
	h.inject(t, "DROP TRIGGER fail_confirmation")
	if s := h.seats(t, key.ID, 0); s.License.Revision != held.License.Revision || !s.Bindings[0].ReactivationRequired || !s.Bindings[1].ReactivationRequired {
		t.Fatal("partial activation")
	}
	for range 2 {
		receipt, err := a.Activate(ctx, fresh)
		if err != nil || receipt.Binding(a.ref) != updated.binding || receipt.ExpiresAt != before.License.ExpiresAt {
			t.Fatal("fresh activation", err)
		}
	}
	_, err = a.Activate(ctx, original)
	expectRejection(t, err, device.BusinessDenied)
	_, err = first.pulse(ctx, false)
	expectRejection(t, err, device.BusinessDenied)
	renewed := h.seats(t, key.ID, 0)
	if renewed.License.Revision != held.License.Revision+1 || renewed.Events[0].Action != "licenses.reactivate" {
		t.Fatal("history")
	}
	if _, err = updated.pulse(ctx, false); err != nil {
		t.Fatal(err)
	}
	if err = updated.check(ctx, "edit", 2); err != nil {
		t.Fatal(err)
	}
	if retry, err := h.licensing.Apply(editor, apply); err != nil || !retry.Repeated || retry.Revision != result.Revision {
		t.Fatal("management replay", err)
	}
	h.seats(t, key.ID, 1)
	_, err = second.pulse(ctx, false)
	expectRejection(t, err, device.BusinessDenied)
	if err = h.s.Withdraw(h.admin, withdraw(grant)); err != nil {
		t.Fatal(err)
	}
	if _, err = h.licensing.Apply(editor, apply); !errors.Is(err, access.ErrDenied) {
		t.Fatal("withdrawn", err)
	}
}

package host

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/app"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
)

func TestPermissionPreviewUsesExecutionScope(t *testing.T) {
	h := rolesFixture(t)
	m, ctx := h.account(t, "planner")
	a, b := h.ref(t, "alpha"), h.ref(t, "beta")
	x := h.bind(t, m, h.builtin(t, "test_deployer"), scopeA)
	y := h.bind(t, m, h.builtin(t, "developer"), scopeB)
	self, err := h.s.Capabilities(ctx)
	if err != nil || len(self.Objects) != 2 || len(self.Permissions) != 0 {
		t.Fatal(self, err)
	}
	for i, test := range []struct {
		ref       api.ObjectRef
		point, id string
	}{{a, "notes.deploy", x.ID}, {b, "notes.logs", y.ID}} {
		obj := self.Objects[i]
		if obj.ID != test.ref.ID || !slices.Equal(obj.Actions, []string{test.point}) || len(obj.Sources) != 1 || obj.Sources[0].BindingID != test.id {
			t.Fatal(obj)
		}
		byObject, err := h.s.EffectivePermissions(h.admin, api.PermissionQuery{Target: &test.ref})
		if err != nil || len(byObject) != 1 || byObject[0].MemberID != m.ID || len(byObject[0].Objects) != 1 || !reflect.DeepEqual(byObject[0].Objects[0], obj) {
			t.Fatal(byObject, err)
		}
	}
	byMember, err := h.s.EffectivePermissions(h.admin, api.PermissionQuery{MemberID: m.ID})
	if err != nil || !reflect.DeepEqual(byMember, []api.Capabilities{self}) {
		t.Fatal(byMember, err)
	}
	if _, err := h.s.EffectivePermissions(ctx, api.PermissionQuery{MemberID: m.ID}); !errors.Is(err, app.ErrDenied) {
		t.Fatal(err)
	}
	for _, q := range []api.PermissionQuery{{MemberID: "unknown"}, {Target: &api.ObjectRef{Module: "notes", ID: "other.alpha"}}} {
		if rows, err := h.s.EffectivePermissions(h.admin, q); !errors.Is(err, app.ErrDenied) || rows != nil {
			t.Fatal("untrusted identity", rows, err)
		}
	}
	c := h.server(t)
	_, token := c.send("/api/v1/login", api.Login{Space: "east", Handle: m.Handle, Password: testSecret + "-rotated"}, "", 200)
	raw, _ := c.send("/api/v1/me/capabilities", nil, token, 200)
	var result api.Capabilities
	if err := json.Unmarshal(raw, &result); err != nil || !reflect.DeepEqual(self, result) {
		t.Fatal(result, err)
	}
	c.send("/api/v1/iam/effective-permissions/preview", api.PermissionQuery{Target: &a}, token, 403)
	_, admin := c.send("/api/v1/login", api.Login{Space: "east", Handle: "admin", Password: testSecret}, "", 200)
	c.send("/api/v1/iam/effective-permissions/preview", api.PermissionQuery{}, admin, 400)
	c.send("/api/v1/iam/effective-permissions/preview", api.PermissionQuery{MemberID: m.ID}, admin, 200)
	c.send("/api/v1/iam/effective-permissions/preview", map[string]any{"memberId": m.ID, "scope": domain.Whole}, admin, 400)
	var count int
	if err := h.db.Read().QueryRow("SELECT (SELECT count(*) FROM jobs)+(SELECT count(*) FROM sample_actions)+(SELECT count(*) FROM sample_reviews)").Scan(&count); err != nil || count != 0 {
		t.Fatal("preview caused effects", count, err)
	}
	if _, err := h.s.Deploy(ctx, b); !errors.Is(err, app.ErrDenied) {
		t.Fatal(err)
	}
	if _, err := h.s.Object(ctx, a); !errors.Is(err, app.ErrDenied) {
		t.Fatal(err)
	}
	if err := h.s.Withdraw(h.admin, api.Withdrawal{ID: x.ID, Revision: x.Revision}); err != nil {
		t.Fatal(err)
	}
	after, err := h.s.Capabilities(ctx)
	if err != nil || len(after.Objects) != 1 || after.Objects[0].ID != b.ID {
		t.Fatal(after, err)
	}
	h.toggle(t, false)
	after, err = h.s.Capabilities(ctx)
	if err != nil || len(after.Objects) != 0 || len(h.snapshot(t).Targets) != 0 {
		t.Fatal(after, err)
	}
}

func TestCapabilitiesPolicyAndIndependence(t *testing.T) {
	h := reviewFixture(t)
	h.bind(t, h.alice, h.builtin(t, "device_operator"), domain.Whole)
	h.bind(t, h.alice, h.builtin(t, "approver"), domain.Whole)
	got, err := h.s.Capabilities(h.applicant)
	if err != nil || len(got.Objects) != 2 {
		t.Fatal(got, err)
	}
	for _, o := range got.Objects {
		if o.ID == h.ref.ID {
			if !slices.Contains(o.Actions, "notes.request") || slices.Contains(o.Actions, "notes.release") || !slices.Equal(o.Conditional, []string{"notes.approve", "notes.release"}) {
				t.Fatal(o)
			}
		} else if o.ID != h.roleLab.ref(t, "alpha").ID || len(o.Conditional) > 0 {
			t.Fatal(o)
		}
	}
	if _, err := h.s.ApproveReview(h.applicant, h.pending(t).ReviewRef); !errors.Is(err, app.ErrDenied) {
		t.Fatal(err)
	}
}

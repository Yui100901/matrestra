package host

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/app"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
)

func TestSeparateAuthorizationViews(t *testing.T) {
	h := rolesFixture(t)
	reader, ctx := h.account(t, "inspector")
	peer, _ := h.account(t, "other-reader")
	hidden := h.create(t, "只属于另一个成员", "notes.logs")
	h.bind(t, peer, hidden, scopeB)
	limit, err := h.s.Delegate(h.admin, api.Delegate{MemberID: reader.ID, Permission: "notes.logs", Scope: scopeA})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.s.Delegate(h.admin, api.Delegate{MemberID: peer.ID, Permission: "notes.logs", Scope: scopeB}); err != nil {
		t.Fatal(err)
	}
	c := h.server(t)
	_, cookie := c.send("/api/v1/login", api.Login{Space: "east", Handle: reader.Handle, Password: testSecret + "-rotated"}, "", 200)
	const path = "/api/v1/iam/authorization/view"
	read := func(page string, status int) api.Authorization {
		t.Helper()
		raw, _ := c.send(path, api.AuthorizationViewQuery{Page: page}, cookie, status)
		var v api.Authorization
		if status == 200 {
			if err := json.Unmarshal(raw, &v); err != nil {
				t.Fatal(err)
			}
			for _, secret := range []string{peer.ID, peer.Handle, hidden.ID, hidden.Name, scopeB.Object} {
				if strings.Contains(string(raw), secret) {
					t.Fatal("unrelated record in", page)
				}
			}
			if len(v.Groups) != 0 || len(v.Targets) != 0 {
				t.Fatal("exposed a group or delegation candidates")
			}
		}
		return v
	}
	read("roles", 400)
	c.send(path, map[string]string{"page": "grants", "memberId": peer.ID}, cookie, 400)
	pages := map[string]string{"grants": "iam.grants_read", "delegation": "iam.limits_read", "effective": "iam.effective_read"}
	for page, point := range pages {
		read(page, 403)
		role := h.create(t, "只读-"+page, point)
		b := h.bind(t, reader, role, domain.Whole)
		me, err := h.s.Me(ctx)
		if err != nil || !slices.Equal(me.Permissions, []string{point}) {
			t.Fatal(me.Permissions, err)
		}
		c.send("/api/v1/iam/authorization", nil, cookie, 403)
		c.send("/api/v1/iam/members", nil, cookie, 403)
		for other := range pages {
			if other != page {
				read(other, 403)
			}
		}
		view := read(page, 200)
		if page == "grants" {
			for _, v := range view.Bindings {
				if v.MemberID != reader.ID {
					t.Fatal("another member in grants")
				}
			}
			if !slices.ContainsFunc(view.Bindings, func(v api.Binding) bool { return v.ID == b.ID }) ||
				!slices.ContainsFunc(view.Roles, func(v api.Role) bool { return v.ID == role.ID }) {
				t.Fatal("missing own binding or role")
			}
		} else if len(view.Bindings)+len(view.Roles) != 0 {
			t.Fatal("unexpected role metadata", page)
		}
		if page == "delegation" {
			if len(view.Limits) != 1 || view.Limits[0].ID != limit.ID ||
				len(view.Permissions) != 1 || view.Permissions[0].Assignable {
				t.Fatal("unexpected limits", view)
			}
		} else if len(view.Limits) != 0 {
			t.Fatal("unexpected limits", page)
		}
		if _, err := h.s.CreateRole(ctx, api.RoleCreate{Name: "forbidden", Permissions: []string{}}); !errors.Is(err, app.ErrDenied) {
			t.Fatal("created role", err)
		}
		if err := h.s.Withdraw(ctx, withdraw(b)); !errors.Is(err, app.ErrDenied) {
			t.Fatal("revoked binding", err)
		}
		if err := h.s.WithdrawLimit(ctx, api.Withdrawal{ID: limit.ID, Revision: limit.Revision}); !errors.Is(err, app.ErrDenied) {
			t.Fatal("revoked limit", err)
		}
		if err := h.s.Withdraw(h.admin, withdraw(b)); err != nil {
			t.Fatal(err)
		}
		read(page, 403)
	}
}

func TestEffectiveViewUsesInspectorObjects(t *testing.T) {
	h := rolesFixture(t)
	m, ctx := h.account(t, "inspector")
	peer, _ := h.account(t, "colleague")
	a, b := h.ref(t, "alpha"), h.ref(t, "beta")
	dev := h.builtin(t, "developer")
	h.bind(t, peer, dev, domain.Whole)
	read := h.bind(t, m, h.create(t, "独立试算", "iam.effective_read"), domain.Whole)
	check := func(member string, target *api.ObjectRef, n int) []api.Capabilities {
		t.Helper()
		rows, err := h.s.EffectivePermissions(ctx, api.PermissionQuery{MemberID: member, Target: target})
		if n < 0 {
			if !errors.Is(err, app.ErrDenied) || rows != nil {
				t.Fatal("not denied", rows, err)
			}
			return nil
		}
		if err != nil || len(rows) != n {
			t.Fatal(rows, err)
		}
		return rows
	}
	check(peer.ID, nil, -1)
	check("unknown", nil, -1)
	check("", &a, -1)
	check(m.ID, nil, 1)
	device := h.bind(t, m, dev, scopeA)
	view, err := h.s.AuthorizationView(ctx, api.AuthorizationViewQuery{Page: "effective"})
	if err != nil || len(view.Targets) != 1 || view.Targets[0].ID != a.ID {
		t.Fatal(view, err)
	}
	if check("", &a, 1)[0].MemberID != m.ID {
		t.Fatal("leaked other member")
	}
	directory := h.bind(t, m, h.create(t, "授权成员目录", "iam.members"), domain.Whole)
	check("", &a, 2)
	row := check(peer.ID, nil, 1)[0]
	if len(row.Objects) != 1 || row.Objects[0].ID != a.ID {
		t.Fatal("unseen resource", row.Objects)
	}
	check(peer.ID, &b, -1)
	check("unrelated-space", nil, -1)
	if err := h.s.Withdraw(h.admin, withdraw(directory)); err != nil {
		t.Fatal(err)
	}
	check(peer.ID, nil, -1)
	if err := h.s.Withdraw(h.admin, withdraw(device)); err != nil {
		t.Fatal(err)
	}
	check("", &a, -1)
	if err := h.s.Withdraw(h.admin, withdraw(read)); err != nil {
		t.Fatal(err)
	}
	check(m.ID, nil, -1)
}

package host

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/app"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

// A minimal installation created before the read-only views must keep its
// original duties, limits, custom roles and members on each startup. Only
// the reserved installation role follows the installed catalog.
func TestAuthorizationViewUpgrade(t *testing.T) {
	points := []string{"iam.grants_read", "iam.limits_read", "iam.effective_read"}
	ctx := t.Context()
	h := &roleLab{lab: newLab(t)}
	legacy := slices.Clone(h.bundles)
	def, err := module.Parse(legacy[1].Manifest)
	if err != nil {
		t.Fatal(err)
	}
	def.Permissions = slices.DeleteFunc(def.Permissions, func(p api.Permission) bool { return slices.Contains(points, p.ID) })
	legacy[1].Manifest, err = json.Marshal(def)
	if err != nil {
		t.Fatal(err)
	}
	h.s, err = app.New(h.bus, legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.s.Prepare(ctx); err != nil {
		t.Fatal(err)
	}
	code, err := h.s.IssueCode(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.s.Bootstrap(ctx, fixtureInput(code)); err != nil {
		t.Fatal(err)
	}
	h.admin = mustLogin(t, h.s, "east", "admin", testSecret)
	actor, session := h.account(t, "designer")
	role := h.create(t, "旧版角色设计", "iam.roles")
	binding := h.bind(t, actor, role, domain.Whole)
	if err := h.s.InstallRoot(ctx, testSecret, true); err != nil {
		t.Fatal(err)
	}
	installer := mustLogin(t, h.s, "east", "root", testSecret)
	before, err := h.s.Me(h.admin)
	if err != nil {
		t.Fatal(err)
	}
	var generation int64
	for range 2 {
		h.s = newAccounts(t, h.lab)
		admin, err := h.s.Me(h.admin)
		if err != nil || !slices.Equal(before.Permissions, admin.Permissions) || before.ViewKey != admin.ViewKey {
			t.Fatal("ordinary admin scope changed", err)
		}
		editor, err := h.s.Me(session)
		if err != nil || editor.Member.ID != actor.ID || !slices.Equal(editor.Permissions, []string{"iam.roles"}) {
			t.Fatal("old custom role expanded", err)
		}
		for _, page := range []string{"grants", "delegation", "effective"} {
			if _, err := h.s.AuthorizationView(session, api.AuthorizationViewQuery{Page: page}); !errors.Is(err, app.ErrDenied) {
				t.Fatal("new read point granted implicitly", page, err)
			}
		}
		current := h.snapshot(t)
		if !slices.ContainsFunc(current.Bindings, func(b api.Binding) bool {
			return b.ID == binding.ID && b.RoleID == role.ID && b.RoleRevision == role.Revision && !b.Revoked
		}) {
			t.Fatal("legacy binding replaced")
		}
		root, err := h.s.Authorization(installer)
		if err != nil {
			t.Fatal(err)
		}
		if generation != 0 && generation != root.Revision {
			t.Fatal("second startup rewrote the catalog")
		}
		generation = root.Revision
		for _, point := range points {
			if offered(t, current, point).Assignable || !offered(t, root, point).Assignable {
				t.Fatal("wrong delegation snapshot", point)
			}
		}
	}
	definition, err := h.s.CreateRole(installer, api.RoleCreate{Name: "升级后单项只读", Permissions: points[:1]})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.s.Grant(installer, grant(actor, definition, domain.Whole)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.s.AuthorizationView(session, api.AuthorizationViewQuery{Page: "grants"}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.s.AuthorizationView(session, api.AuthorizationViewQuery{Page: "effective"}); !errors.Is(err, app.ErrDenied) {
		t.Fatal(err)
	}
}

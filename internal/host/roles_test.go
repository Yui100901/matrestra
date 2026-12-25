package host

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/app"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	"github.com/Yui100901/matrestra/internal/modules/notes"
	"github.com/Yui100901/matrestra/internal/modules/reports"
	"github.com/Yui100901/matrestra/internal/platform/lifecycle"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

type roleLab struct {
	*lab
	s     *app.Service
	admin context.Context
	owner api.Member
}

func rolesFixture(t *testing.T) *roleLab {
	t.Helper()
	h := newLab(t, notes.Bundle, reports.Bundle)
	s := newAccounts(t, h)
	code, err := s.IssueCode(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Bootstrap(t.Context(), fixtureInput(code)); err != nil {
		t.Fatal(err)
	}
	admin := mustLogin(t, s, "east", "admin", testSecret)
	acct, err := s.Me(admin)
	if err != nil {
		t.Fatal(err)
	}
	m, err := lifecycle.New(t.Context(), h.bus, h.bundles, s.Authorize)
	if err != nil {
		t.Fatal(err)
	}
	h.Manager = m
	x := &roleLab{h, s, admin, acct.Member}
	x.toggle(t, true)
	return x
}

func (h *roleLab) toggle(t *testing.T, on bool) {
	t.Helper()
	p, err := h.Preview(h.admin, "notes", on)
	if err != nil || p.Token == "" {
		t.Fatal("module preview", err)
	}
	if _, err := h.Apply(h.admin, p.Token); err != nil {
		t.Fatal(err)
	}
}

func (h *roleLab) account(t *testing.T, handle string) (api.Member, context.Context) {
	t.Helper()
	member, err := h.s.AddMember(h.admin, api.AddMember{Kind: "person", Handle: handle, DisplayName: handle, InitialPassword: testSecret})
	if err != nil {
		t.Fatal(err)
	}
	first := mustLogin(t, h.s, "east", handle, testSecret)
	next := testSecret + "-rotated"
	if err := h.s.ChangePassword(first, api.PasswordChange{Current: testSecret, Next: next}); err != nil {
		t.Fatal(err)
	}
	return member, mustLogin(t, h.s, "east", handle, next)
}

func (h *roleLab) snapshot(t *testing.T) api.Authorization {
	t.Helper()
	a, err := h.s.Authorization(h.admin)
	if err != nil {
		t.Fatal(err)
	}
	return a
}
func (h *roleLab) builtin(t *testing.T, code string) api.Role {
	t.Helper()
	for _, r := range h.snapshot(t).Roles {
		if r.Builtin == code {
			return r
		}
	}
	t.Fatal("no role", code)
	return api.Role{}
}
func (h *roleLab) create(t *testing.T, name string, points ...string) api.Role {
	t.Helper()
	r, err := h.s.CreateRole(h.admin, api.RoleCreate{Name: name, Permissions: append([]string{}, points...)})
	if err != nil {
		t.Fatal(name, err)
	}
	return r
}
func revision(r api.Role) api.RoleUpdate {
	return api.RoleUpdate{ID: r.ID, Revision: r.Revision, Name: r.Name, State: r.State, Permissions: r.Permissions}
}
func grant(m api.Member, r api.Role, scope api.Scope) api.Grant {
	return api.Grant{MemberID: m.ID, RoleID: r.ID, RoleRevision: r.Revision, Scopes: []api.Scope{scope}}
}
func (h *roleLab) bind(t *testing.T, m api.Member, r api.Role, scope api.Scope) api.Binding {
	t.Helper()
	b, err := h.s.Grant(h.admin, grant(m, r, scope))
	if err != nil {
		t.Fatalf("grant %s: %v", r.Name, err)
	}
	return b
}
func withdraw(b api.Binding) api.Withdrawal { return api.Withdrawal{ID: b.ID, Revision: b.Revision} }

var scopeA = api.Scope{Project: "A", Environment: "test", Node: "A1", Object: "alpha"}
var scopeB = api.Scope{Project: "B", Environment: "test", Node: "B1", Object: "beta"}

func TestR1RoleVersions(t *testing.T) {
	h := rolesFixture(t)
	s, ctx := h.s, h.admin
	base := h.snapshot(t)
	if len(base.Roles) != 11 || len(base.Bindings) != 2 {
		t.Fatal("initial inventory", len(base.Roles), len(base.Bindings))
	}
	for _, r := range base.Roles {
		if r.Builtin == "" || len(r.Permissions) == 0 {
			t.Fatal("missing duty")
		}
		if _, err := s.UpdateRole(ctx, revision(r)); !errors.Is(err, app.ErrDenied) {
			t.Fatal("mutable builtin", r.Name, err)
		}
	}
	_, core, owner := withOwner(t)
	if minimal, err := core.Authorization(owner); err != nil || len(minimal.Roles) != 3 {
		t.Fatal("optional role in core", err)
	}
	for _, list := range [][]string{nil, {"notes.write"}, {"notes.read", "notes.read"}, {"notes.unknown"}, {"reports.read"}} {
		if _, err := s.CreateRole(ctx, api.RoleCreate{Name: "invalid", Permissions: list}); err == nil {
			t.Fatal("accepted invalid points", list)
		}
	}
	empty := h.create(t, "空角色")
	if len(empty.Permissions) != 0 {
		t.Fatal("blank was not empty")
	}
	member, memberCtx := h.account(t, "reader")
	developer := h.builtin(t, "developer")
	h.bind(t, member, developer, scopeA)
	copy, err := s.CopyRole(ctx, api.RoleCopy{ID: developer.ID, Revision: developer.Revision, Name: "开发二组"})
	if err != nil || copy.Builtin != "" || !slices.Equal(copy.Permissions, developer.Permissions) {
		t.Fatal(copy, err)
	}
	now := h.snapshot(t)
	if len(now.Bindings) != 3 || len(now.Limits) != len(base.Limits) {
		t.Fatal("copied grants or delegation")
	}
	for _, b := range now.Bindings {
		if b.RoleID == copy.ID {
			t.Fatal("copied member")
		}
	}
	// Rename the copied role itself. Its new grant and the source role's
	// independent grant must each preserve their own scope and identity.
	copiedBinding := h.bind(t, member, copy, scopeB)
	renamed := revision(copy)
	renamed.Name = "开发协作二组"
	newCopy, err := s.UpdateRole(ctx, renamed)
	if err != nil || newCopy.ID != copy.ID || !slices.Equal(newCopy.Permissions, developer.Permissions) {
		t.Fatal("copied role rename", err)
	}
	for _, check := range []struct{ object, role string }{{"alpha", developer.ID}, {"beta", copy.ID}} {
		item, err := s.Object(memberCtx, h.ref(t, check.object))
		if err != nil || len(item.Sources) != 1 || item.Sources[0].RoleID != check.role {
			t.Fatal("role or scope changed on rename", check.object, err)
		}
		if check.role == copy.ID && item.Sources[0].BindingID != copiedBinding.ID {
			t.Fatal("copied binding replaced")
		}
	}
	editor := h.create(t, "处理组", "notes.read", "notes.write")
	binding := h.bind(t, member, editor, domain.Whole)
	stale := revision(editor)
	edit := stale
	edit.Name = "改名后的处理组"
	updated, err := s.UpdateRole(ctx, edit)
	if err != nil || updated.Revision != 2 || editor.ID != updated.ID {
		t.Fatal(err)
	}
	if _, err := s.UpdateRole(ctx, stale); !errors.Is(err, app.ErrConflict) {
		t.Fatal("stale update")
	}
	if _, err := s.Grant(ctx, grant(member, editor, domain.Whole)); !errors.Is(err, app.ErrConflict) {
		t.Fatal("stale grant")
	}
	if _, err := h.Page(memberCtx, "notes"); err != nil {
		t.Fatal("rename lost access", err)
	}
	if _, err := h.Page(ctx, "notes"); !errors.Is(err, lifecycle.ErrDenied) {
		t.Fatal("delegation implies execution")
	}
	if err := s.Withdraw(ctx, withdraw(binding)); err != nil {
		t.Fatal(err)
	}
	if err := s.Withdraw(ctx, withdraw(binding)); !errors.Is(err, app.ErrConflict) {
		t.Fatal("stale revoke")
	}
	if _, err := h.Page(memberCtx, "notes"); !errors.Is(err, lifecycle.ErrDenied) {
		t.Fatal("withdraw ineffective")
	}
	edit = revision(updated)
	edit.State = "archived"
	archived, err := s.UpdateRole(ctx, edit)
	if err != nil {
		t.Fatal(err)
	}
	edit = revision(archived)
	edit.State = "active"
	if _, err := s.UpdateRole(ctx, edit); !errors.Is(err, app.ErrConflict) {
		t.Fatal("archive undone")
	}
	var versions int
	if err := h.db.Read().QueryRow("SELECT count(*) FROM role_versions WHERE role_id=?", editor.ID).Scan(&versions); err != nil || versions != 3 {
		t.Fatal(versions, err)
	}
}

func TestR3SeparateDelegation(t *testing.T) {
	h := rolesFixture(t)
	s, ctx := h.s, h.admin
	manager, limited := h.account(t, "limited")
	recipient, _ := h.account(t, "member")
	designer := h.create(t, "受限管理员", "iam.roles", "iam.bindings")
	h.bind(t, manager, designer, domain.Whole)
	role := h.builtin(t, "test_deployer")
	until := h.now.Add(time.Hour).UnixMilli()
	req := grant(recipient, role, scopeA)
	req.EndsAt = until
	if _, err := s.Grant(limited, req); !errors.Is(err, app.ErrDenied) {
		t.Fatal("unbounded issuer", err)
	}
	limit, err := s.Delegate(ctx, api.Delegate{MemberID: manager.ID, Permission: "notes.deploy", Scope: scopeA, EndsAt: until})
	if err != nil {
		t.Fatal(err)
	}
	directory, err := s.Authorization(limited)
	if err != nil {
		t.Fatal(err)
	}
	if p := offered(t, directory, "notes.deploy"); !p.Assignable || p.Delegation != "limited" {
		t.Fatal(p)
	}
	if p := offered(t, directory, "iam.roles"); p.Assignable {
		t.Fatal("execution became delegation", p)
	}
	if _, err := s.Grant(limited, req); err != nil {
		t.Fatal("within limit", err)
	}
	for _, bad := range []func(*api.Grant){
		func(g *api.Grant) { g.EndsAt = 0 }, func(g *api.Grant) { g.EndsAt++ },
		func(g *api.Grant) { g.Scopes = []api.Scope{scopeB} }, func(g *api.Grant) { g.Scopes = []api.Scope{scopeA, scopeB} },
		func(g *api.Grant) { g.Scopes = []api.Scope{domain.Whole} }, func(g *api.Grant) { g.MemberID = manager.ID },
	} {
		next := req
		bad(&next)
		if _, err := s.Grant(limited, next); !errors.Is(err, app.ErrDenied) {
			t.Fatal("bad delegation accepted", next, err)
		}
	}
	edit := revision(designer)
	edit.Permissions = append(edit.Permissions, "notes.deploy")
	if _, err := s.UpdateRole(limited, edit); !errors.Is(err, app.ErrDenied) {
		t.Fatal("privilege through role edit", err)
	}
	blank := h.create(t, "受管角色", "notes.deploy")
	h.bind(t, recipient, blank, scopeB)
	edit = revision(blank)
	edit.Name = "越界修改"
	if _, err := s.UpdateRole(limited, edit); !errors.Is(err, app.ErrDenied) {
		t.Fatal("indirect role change bypass", err)
	}
	if err := s.WithdrawLimit(ctx, api.Withdrawal{ID: limit.ID, Revision: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Grant(limited, req); !errors.Is(err, app.ErrDenied) {
		t.Fatal("used revoked limit")
	}
	directory, err = s.Authorization(limited)
	if err != nil {
		t.Fatal(err)
	}
	if p := offered(t, directory, "notes.deploy"); p.Assignable || p.Delegation != "revoked" {
		t.Fatal(p)
	}
}

func TestDelegationWindowAndDependencies(t *testing.T) {
	h := rolesFixture(t)
	manager, limited := h.account(t, "designer")
	h.bind(t, manager, h.create(t, "角色设计", "iam.roles"), domain.Whole)
	until := h.now.Add(3 * time.Minute).UnixMilli()
	grantPoint := func(point string, start int64) api.Limit {
		v, err := h.s.Delegate(h.admin, api.Delegate{MemberID: manager.ID, Permission: point, Scope: domain.Whole, StartsAt: start, EndsAt: until})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	get := func(point string) api.AvailablePermission {
		page, err := h.s.Authorization(limited)
		if err != nil {
			t.Fatal(err)
		}
		return offered(t, page, point)
	}
	grantPoint("notes.write", 0)
	read := grantPoint("notes.read", h.now.Add(time.Minute).UnixMilli())
	if p := get("notes.read"); p.Delegation != "future" || p.Assignable {
		t.Fatal(p)
	}
	if p := get("notes.write"); p.Assignable || !slices.Equal(p.BlockedBy, []string{"notes.read"}) {
		t.Fatal(p)
	}
	h.now = h.now.Add(time.Minute)
	if p := get("notes.write"); !p.Assignable || p.Delegation != "limited" {
		t.Fatal(p)
	}
	change := api.RoleCreate{Name: "临时笔记", Permissions: []string{"notes.read", "notes.write"}}
	if _, err := h.s.CreateRole(limited, change); err != nil {
		t.Fatal(err)
	}
	if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "UPDATE delegation_limits SET capability_version=2 WHERE id=?", read.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if p := get("notes.read"); p.Delegation != "version" || p.LimitVersion != 2 || p.Assignable {
		t.Fatal(p)
	}
	if p := get("notes.write"); p.Assignable {
		t.Fatal("outdated prerequisite", p)
	}
	change.Name = "委派已更新"
	if _, err := h.s.CreateRole(limited, change); !errors.Is(err, app.ErrDenied) {
		t.Fatal(err)
	}
	h.now = h.now.Add(2 * time.Minute)
	if p := get("notes.write"); p.Delegation != "expired" || p.Assignable {
		t.Fatal(p)
	}
}

func TestR5LastAdministrator(t *testing.T) {
	h := rolesFixture(t)
	member, second := h.account(t, "alternate")
	for _, code := range []string{"space_admin", "platform_admin"} {
		r := h.builtin(t, code)
		in := grant(member, r, domain.Whole)
		in.EndsAt = h.now.Add(time.Minute).UnixMilli()
		if _, err := h.s.Grant(h.admin, in); err != nil {
			t.Fatal(err)
		}
	}
	disable := func(ctx context.Context, m api.Member) error {
		return h.s.UpdateMember(ctx, api.UpdateMember{ID: m.ID, Enabled: false, Revision: m.Revision})
	}
	if err := disable(second, h.owner); !errors.Is(err, app.ErrLastAdmin) {
		t.Fatal("temporary admin counted", err)
	}
	for _, code := range []string{"space_admin", "platform_admin"} {
		h.bind(t, member, h.builtin(t, code), domain.Whole)
	}
	result := make(chan error, 2)
	go func() { result <- disable(second, h.owner) }()
	go func() { result <- disable(h.admin, member) }()
	successes := 0
	for range 2 {
		err := <-result
		if err == nil {
			successes++
		} else if !errors.Is(err, app.ErrSession) && !errors.Is(err, app.ErrLastAdmin) {
			t.Fatal(err)
		}
	}
	if successes != 1 {
		t.Fatalf("concurrent removals=%d", successes)
	}
	var enabled int
	if err := h.db.Read().QueryRow("SELECT count(*) FROM memberships WHERE enabled=1").Scan(&enabled); err != nil || enabled != 1 {
		t.Fatal(enabled, err)
	}
}

func offered(t *testing.T, snapshot api.Authorization, id string) api.AvailablePermission {
	t.Helper()
	for _, p := range snapshot.Permissions {
		if p.ID == id {
			return p
		}
	}
	t.Fatal("unknown permission", id)
	return api.AvailablePermission{}
}

func TestR7NoImplicitUpgrade(t *testing.T) {
	h := rolesFixture(t)
	before := h.snapshot(t)
	old := h.builtin(t, "developer")
	def, err := module.Parse(notes.Bundle.Manifest)
	if err != nil {
		t.Fatal(err)
	}
	def.Permissions = append(def.Permissions, api.Permission{ID: "notes.new_danger", Label: "新增高危点", Risk: "high", Version: 1, Scope: "object", Policy: "ordinary", Duties: []string{"developer"}})
	replacement := notes.Bundle
	replacement.Manifest, err = json.Marshal(def)
	if err != nil {
		t.Fatal(err)
	}
	bundles := slices.Clone(h.bundles)
	bundles[2] = replacement
	upgraded, err := app.New(h.bus, bundles)
	if err != nil {
		t.Fatal(err)
	}
	if err := upgraded.Prepare(t.Context()); err != nil {
		t.Fatal(err)
	}
	after, err := upgraded.Authorization(h.admin)
	if err != nil || len(after.Limits) != len(before.Limits) || len(after.Permissions) != len(before.Permissions)+1 {
		t.Fatal("silent delegation", err)
	}
	if p := offered(t, after, "notes.new_danger"); p.Assignable || p.Delegation != "missing" || p.Version != 1 || p.LimitVersion != 0 {
		t.Fatal("upgrade appeared assignable", p)
	}
	if !offered(t, after, "notes.deploy").Assignable {
		t.Fatal("old point lost")
	}
	for _, r := range after.Roles {
		if r.ID == old.ID && !slices.Equal(old.Permissions, r.Permissions) {
			t.Fatal("existing role expanded")
		}
	}
	if _, err := upgraded.CreateRole(h.admin, api.RoleCreate{Name: "委派新增项", Permissions: []string{"notes.new_danger"}}); !errors.Is(err, app.ErrDenied) {
		t.Fatal("silently extended issuer", err)
	}
	if err := upgraded.AdoptPermission(t.Context(), "east", "admin", "notes.new_danger", 2); !errors.Is(err, app.ErrInvalid) {
		t.Fatal("wrong capability version", err)
	}
	if err := upgraded.AdoptPermission(t.Context(), "east", "admin", "notes.new_danger", 1); err != nil {
		t.Fatal(err)
	}
	if err := upgraded.AdoptPermission(t.Context(), "east", "admin", "notes.new_danger", 1); !errors.Is(err, app.ErrConflict) {
		t.Fatal("duplicate adoption", err)
	}
	if _, err := upgraded.CreateRole(h.admin, api.RoleCreate{Name: "委派新增项", Permissions: []string{"notes.new_danger"}}); err != nil {
		t.Fatal("explicit installation failed", err)
	}
	after, err = upgraded.Authorization(h.admin)
	if err != nil {
		t.Fatal(err)
	}
	if p := offered(t, after, "notes.new_danger"); !p.Assignable || p.Delegation != "current" || p.LimitVersion != 1 {
		t.Fatal("missing adopted point", p)
	}
	caps, err := upgraded.Capabilities(h.admin)
	if err != nil || len(caps.Objects) > 0 || slices.Contains(caps.Permissions, "notes.new_danger") {
		t.Fatal("delegation granted execution", err)
	}
}

func TestAuthorizationAuditRollback(t *testing.T) {
	h := rolesFixture(t)
	before := h.snapshot(t)
	err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `CREATE TRIGGER fail_role_audit BEFORE INSERT ON audit_records WHEN NEW.action='role.create' BEGIN SELECT RAISE(ABORT,'injected'); END;`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.s.CreateRole(h.admin, api.RoleCreate{Name: "不能保留", Permissions: []string{}}); err == nil {
		t.Fatal("missing audit failure")
	}
	after := h.snapshot(t)
	if after.Revision != before.Revision || len(before.Roles) != len(after.Roles) {
		t.Fatal("partial commit")
	}
}

func TestR6LiveBindingsAndReceipts(t *testing.T) {
	h := rolesFixture(t)
	member, ctx := h.account(t, "writer")
	r := h.create(t, "收件组", "notes.read", "notes.write")
	in := grant(member, r, domain.Whole)
	in.StartsAt = h.now.Add(time.Minute).UnixMilli()
	in.EndsAt = h.now.Add(2 * time.Minute).UnixMilli()
	if _, err := h.s.Grant(h.admin, in); err != nil {
		t.Fatal(err)
	}
	version, err := h.s.SessionState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Page(ctx, "notes"); !errors.Is(err, lifecycle.ErrDenied) {
		t.Fatal("early access")
	}
	h.now = h.now.Add(time.Minute)
	if next, err := h.s.SessionState(ctx); err != nil || next == version {
		t.Fatal("stale session notification")
	}
	if _, err := h.Page(ctx, "notes"); err != nil {
		t.Fatal("inclusive start", err)
	}
	second := h.bind(t, member, r, domain.Whole)
	if err := h.s.Withdraw(h.admin, withdraw(second)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Page(ctx, "notes"); err != nil {
		t.Fatal("independent grant lost", err)
	}
	edit := revision(r)
	edit.State = "disabled"
	r, err = h.s.UpdateRole(h.admin, edit)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Page(ctx, "notes"); !errors.Is(err, lifecycle.ErrDenied) {
		t.Fatal("disabled role")
	}
	edit = revision(r)
	edit.State = "active"
	if _, err := h.s.UpdateRole(h.admin, edit); err != nil {
		t.Fatal(err)
	}
	op, err := h.Start(ctx, "notes")
	if err != nil {
		t.Fatal(err)
	}
	h.toggle(t, false)
	if err := h.Receipt(ctx, "notes", op); err != nil {
		t.Fatal("receipt during drain", err)
	}
	if _, err := h.Start(ctx, "notes"); err == nil {
		t.Fatal("disabled module accepted new work")
	}
	if me, err := h.s.Me(ctx); err != nil || slices.Contains(me.Permissions, "notes.read") {
		t.Fatal("disabled capability")
	}
	h.toggle(t, true)
	h.now = h.now.Add(time.Minute)
	if _, err := h.Page(ctx, "notes"); !errors.Is(err, lifecycle.ErrDenied) {
		t.Fatal("expiry not exclusive")
	}
}

func TestRoleSpaceIsolation(t *testing.T) {
	h := rolesFixture(t)
	secret := h.create(t, "仅东侧可见", "notes.logs")
	dest, err := h.s.CreateSpace(h.admin, api.CreateSpace{Slug: "west", Name: "西侧"})
	if err != nil {
		t.Fatal(err)
	}
	token, err := h.s.Switch(h.admin, api.SwitchSpace{ID: dest.ID})
	if err != nil {
		t.Fatal(err)
	}
	west := app.WithSession(t.Context(), token)
	snapshot, err := h.s.Authorization(west)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range snapshot.Roles {
		if r.ID == secret.ID || r.Name == secret.Name {
			t.Fatal("cross-space information")
		}
	}
	if _, err := h.s.UpdateRole(west, revision(secret)); !errors.Is(err, app.ErrDenied) {
		t.Fatal("foreign update")
	}
	if _, err := h.s.CopyRole(west, api.RoleCopy{ID: secret.ID, Revision: 1, Name: "副本"}); !errors.Is(err, app.ErrDenied) {
		t.Fatal("foreign copy")
	}
	if _, err := h.s.Delegate(west, api.Delegate{MemberID: h.owner.ID, Permission: "notes.logs", Scope: scopeA}); !errors.Is(err, app.ErrDenied) {
		t.Fatal("foreign limit")
	}
}

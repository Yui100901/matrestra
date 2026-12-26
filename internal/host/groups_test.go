package host

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/app"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
)

func groupInput(r api.Role, m api.Member, sc api.Scope) api.GroupCreate {
	return api.GroupCreate{Name: "甲组", RoleID: r.ID, GroupSelection: api.GroupSelection{RoleRevision: r.Revision, MemberIDs: []string{m.ID}, Scopes: []api.Scope{sc}}}
}
func editGroup(g api.GrantGroup, members ...string) api.GroupUpdate {
	return api.GroupUpdate{ID: g.ID, Revision: g.Revision, GroupSelection: api.GroupSelection{RoleRevision: g.RoleRevision, MemberIDs: append([]string{}, members...), Scopes: g.Scopes}}
}

func TestR3DynamicMembershipAndTargetLimits(t *testing.T) {
	h := rolesFixture(t)
	s := h.s
	manager, limited := h.account(t, "issuer")
	first, one := h.account(t, "one")
	second, two := h.account(t, "two")
	h.bind(t, manager, h.create(t, "授权管理", "iam.roles", "iam.bindings", "iam.members"), domain.Whole)
	appID, err := s.AddMember(limited, api.AddMember{Kind: "application", Handle: "linked", DisplayName: "关联应用"})
	if err != nil {
		t.Fatal(err)
	}
	until := h.now.Add(time.Hour).UnixMilli()
	limit, err := s.Delegate(h.admin, api.Delegate{MemberID: manager.ID, Permission: "notes.logs", Scope: scopeA, EndsAt: until})
	if err != nil {
		t.Fatal(err)
	}
	r := h.create(t, "分组查看", "notes.logs")
	in := groupInput(r, first, scopeA)
	if _, err := s.CreateGroup(limited, in); !errors.Is(err, app.ErrDenied) {
		t.Fatal("term escaped", err)
	}
	in.EndsAt = until
	g, err := s.CreateGroup(limited, in)
	if err != nil || len(g.MemberIDs) != 1 || g.Revision != 1 {
		t.Fatal("create", g, err)
	}
	alpha, beta := h.ref(t, "alpha"), h.ref(t, "beta")
	item, err := s.Object(one, alpha)
	if err != nil || len(item.Sources) != 1 || item.Sources[0].GroupID != g.ID {
		t.Fatal("untraceable grouped grant", err)
	}
	initial := item.Sources[0].BindingID
	assertDenied := func(ctx context.Context, edit api.GroupUpdate) {
		t.Helper()
		if _, err := s.UpdateGroup(ctx, edit); !errors.Is(err, app.ErrDenied) {
			t.Fatal("unauthorized expansion", err)
		}
	}
	// Neither the original owner nor another administrator can use this
	// group to give the owner access through a different principal.
	for _, ctx := range []context.Context{limited, h.admin} {
		for _, id := range []string{manager.ID, appID.ID, "outside"} {
			assertDenied(ctx, editGroup(g, first.ID, second.ID, id))
		}
		bad := editGroup(g, first.ID)
		bad.Scopes = []api.Scope{scopeA, scopeB}
		assertDenied(ctx, bad)
	}
	if _, err := s.Object(two, alpha); !errors.Is(err, app.ErrDenied) {
		t.Fatal("partial group mutation", err)
	}
	if _, err := s.Object(one, beta); !errors.Is(err, app.ErrDenied) {
		t.Fatal("broader targets", err)
	}
	if _, err := s.Object(limited, alpha); !errors.Is(err, app.ErrDenied) {
		t.Fatal("issuer got execution", err)
	}
	if snapshot := h.snapshot(t); len(snapshot.Groups) != 1 || snapshot.Groups[0].Revision != 1 {
		t.Fatal("partial group revision")
	}
	prior := editGroup(g, first.ID, second.ID)
	g, err = s.UpdateGroup(limited, prior)
	if err != nil || g.Revision != 2 {
		t.Fatal("valid addition", err)
	}
	if _, err := s.UpdateGroup(limited, prior); !errors.Is(err, app.ErrConflict) {
		t.Fatal("stale group", err)
	}
	if obj, err := s.Object(one, alpha); err != nil || len(obj.Sources) != 1 || obj.Sources[0].BindingID != initial {
		t.Fatal("unrelated member grant changed", err)
	}
	if _, err := s.Object(two, alpha); err != nil {
		t.Fatal("missing new grant", err)
	}
	// Changing a referenced role also requires the group owner's limits.
	change := revision(r)
	change.Permissions = append(change.Permissions, "notes.deploy")
	if _, err := s.UpdateRole(h.admin, change); !errors.Is(err, app.ErrDenied) {
		t.Fatal("role expansion", err)
	}
	change = revision(r)
	change.Name = "改名后仍可查看"
	r, err = s.UpdateRole(h.admin, change)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateGroup(limited, editGroup(g, first.ID)); !errors.Is(err, app.ErrConflict) {
		t.Fatal("stale role")
	}
	g.RoleRevision = r.Revision
	if err := s.WithdrawLimit(h.admin, api.Withdrawal{ID: limit.ID, Revision: limit.Revision}); err != nil {
		t.Fatal(err)
	}
	direct := h.bind(t, first, r, scopeA)
	g, err = s.UpdateGroup(limited, editGroup(g, second.ID))
	if err != nil {
		t.Fatal("removal blocked after loss of delegation", err)
	}
	if obj, err := s.Object(one, alpha); err != nil || len(obj.Sources) != 1 || obj.Sources[0].BindingID != direct.ID {
		t.Fatal("direct authorization disturbed", err)
	}
	assertDenied(limited, editGroup(g, first.ID, second.ID))
	assertDenied(h.admin, editGroup(g, first.ID, second.ID))
	g, err = s.UpdateGroup(limited, editGroup(g))
	if err != nil || len(g.MemberIDs) != 0 {
		t.Fatal("empty group", err)
	}
	if _, err := s.Object(two, alpha); !errors.Is(err, app.ErrDenied) {
		t.Fatal("removed member retained access", err)
	}
}

func TestR3ReviewedScopeChangeAndDirectWithdrawal(t *testing.T) {
	h := rolesFixture(t)
	m, ctx := h.account(t, "reviewed")
	r := h.builtin(t, "test_deployer")
	create := groupInput(r, m, scopeA)
	c := h.server(t)
	_, token := c.send("/api/v1/login", api.Login{Space: "east", Handle: "admin", Password: testSecret}, "", 200)
	const path = "/api/v1/iam/groups"
	for _, scope := range []api.Scope{domain.Whole, {Project: "A", Environment: "test", Node: "B1", Object: "alpha"}} {
		in := create
		in.Scopes = []api.Scope{scope}
		if _, err := h.s.CreateGroup(h.admin, in); err == nil {
			t.Fatal("wildcard or nonexistent group target")
		}
	}
	raw, _ := c.send(path, create, token, 200)
	var g api.GrantGroup
	if err := json.Unmarshal(raw, &g); err != nil {
		t.Fatal(err)
	}
	queued, err := h.s.Deploy(ctx, h.ref(t, "alpha"))
	if err != nil {
		t.Fatal(err)
	}
	update := editGroup(g, m.ID)
	update.Scopes = []api.Scope{scopeB}
	// Two editors working from a common snapshot cannot both commit.
	results := make(chan error, 2)
	for range 2 {
		go func() { _, err := h.s.UpdateGroup(h.admin, update); results <- err }()
	}
	a, b := <-results, <-results
	if !(a == nil && errors.Is(b, app.ErrConflict) || b == nil && errors.Is(a, app.ErrConflict)) {
		t.Fatal(a, b)
	}
	h.runJob(t, queued.ID, "failed")
	if _, err := h.s.Deploy(ctx, h.ref(t, "alpha")); !errors.Is(err, app.ErrDenied) {
		t.Fatal("old group scope", err)
	}
	queued, err = h.s.Deploy(ctx, h.ref(t, "beta"))
	if err != nil || len(queued.Sources) != 1 || queued.Sources[0].GroupID != g.ID {
		t.Fatal("new scope", err)
	}
	g = h.snapshot(t).Groups[0]
	if !slices.Equal(g.Scopes, []api.Scope{scopeB}) {
		t.Fatal("wrong saved target")
	}
	source := queued.Sources[0]
	if err := h.s.Withdraw(h.admin, api.Withdrawal{ID: source.BindingID, Revision: source.BindingRevision}); err != nil {
		t.Fatal(err)
	}
	h.runJob(t, queued.ID, "failed")
	c.send(path+"/update", editGroup(g, m.ID), token, 409)
	saved := h.snapshot(t).Groups[0]
	if len(saved.MemberIDs) != 0 || saved.Revision != g.Revision+1 {
		t.Fatal("withdraw did not invalidate group")
	}
	h.effectCount(t, "notes.deploy", 0)
}

func TestGroupPreviewChangesOnlyReviewedRecipients(t *testing.T) {
	h := rolesFixture(t)
	one, _ := h.account(t, "one")
	two, _ := h.account(t, "two")
	role := h.create(t, "浏览记录", "notes.logs")
	direct := h.bind(t, one, role, scopeB)
	in := groupInput(role, one, scopeA)
	in.MemberIDs = append(in.MemberIDs, two.ID)
	in.Scopes = append(in.Scopes, scopeB)
	impact, cmd := h.plan(t, api.RoleChange{CreateGroup: &in})
	if len(impact.Members) != 2 || !slices.Equal(impact.Remaining, []string{direct.ID}) || !slices.Equal(impact.Added, role.Permissions) {
		t.Fatal(impact)
	}
	substitute := in
	substitute.MemberIDs = []string{one.ID}
	changed := cmd
	changed.Change.CreateGroup = &substitute
	if _, err := h.s.ApplyChange(h.admin, changed); !errors.Is(err, app.ErrConflict) {
		t.Fatal("recipient substitution", err)
	}
	receipt, err := h.s.ApplyChange(h.admin, cmd)
	if err != nil || receipt.GroupID == "" {
		t.Fatal("reviewed group", err)
	}
	if _, err := h.s.ApplyChange(h.admin, cmd); !errors.Is(err, app.ErrConflict) {
		t.Fatal("preview replay", err)
	}
	snapshot := h.snapshot(t)
	group := snapshot.Groups[0]
	update := editGroup(group, two.ID)
	impact, cmd = h.plan(t, api.RoleChange{UpdateGroup: &update})
	if len(impact.Affected) != 1 || !slices.Equal(impact.Members, []string{one.ID}) || !slices.Equal(impact.Remaining, []string{direct.ID}) ||
		!slices.Equal(impact.Removed, role.Permissions) || len(impact.Added) > 0 {
		t.Fatal("membership-only impact", impact)
	}
	if _, err := h.s.ApplyChange(h.admin, cmd); err != nil {
		t.Fatal(err)
	}
	update = editGroup(h.snapshot(t).Groups[0], two.ID)
	update.Scopes = []api.Scope{scopeB}
	impact, cmd = h.plan(t, api.RoleChange{UpdateGroup: &update})
	if len(impact.Affected) != 1 || !slices.Equal(impact.Members, []string{two.ID}) || len(impact.Remaining) != 0 {
		t.Fatal("new scope should replace the binding", impact)
	}
	if _, err := h.s.ApplyChange(h.admin, cmd); err != nil {
		t.Fatal(err)
	}
}

func TestConfirmedGroupEndpoints(t *testing.T) {
	h := rolesFixture(t)
	one, _ := h.account(t, "first")
	two, _ := h.account(t, "second")
	role := h.create(t, "组内日志", "notes.logs")
	c := h.server(t)
	_, token := c.send("/api/v1/login", api.Login{Space: "east", Handle: "admin", Password: testSecret}, "", 200)
	preview := func(change api.RoleChange) *api.GroupConfirmation {
		t.Helper()
		change.Revision = h.snapshot(t).Revision
		raw, _ := c.send("/api/v1/iam/changes/preview", change, token, 200)
		var impact api.ChangeImpact
		if err := json.Unmarshal(raw, &impact); err != nil {
			t.Fatal(err)
		}
		return &api.GroupConfirmation{SpaceRevision: change.Revision, Token: impact.Token, ExpiresAt: impact.ExpiresAt}
	}
	const path = "/api/v1/iam/groups"
	create := api.CreateGroupRequest{GroupCreate: groupInput(role, one, scopeA)}
	create.Confirmation = preview(api.RoleChange{CreateGroup: &create.GroupCreate})
	create.MemberIDs = []string{two.ID}
	c.send(path, create, token, 409)
	create.MemberIDs = []string{one.ID}
	raw, _ := c.send(path, create, token, 200)
	c.send(path, create, token, 409)
	var group api.GrantGroup
	if err := json.Unmarshal(raw, &group); err != nil || group.ID == "" {
		t.Fatal(err, group)
	}
	update := api.UpdateGroupRequest{GroupUpdate: editGroup(group, one.ID, two.ID)}
	update.Confirmation = preview(api.RoleChange{UpdateGroup: &update.GroupUpdate})
	update.Scopes = []api.Scope{scopeB}
	c.send(path+"/update", update, token, 409)
	update.Scopes = []api.Scope{scopeA}
	c.send(path+"/update", update, token, 200)
	c.send(path+"/update", update, token, 409)
	saved := h.snapshot(t).Groups
	if len(saved) != 1 || saved[0].Revision != 2 || len(saved[0].MemberIDs) != 2 || !slices.Equal(saved[0].Scopes, []api.Scope{scopeA}) {
		t.Fatal(saved)
	}
}

func TestManualLimitVersionAndSelfDenial(t *testing.T) {
	h := rolesFixture(t)
	one, ctx := h.account(t, "recipient")
	in := api.Delegate{Permission: "notes.logs", MemberID: h.owner.ID, Scope: scopeA}
	if _, err := h.s.Delegate(h.admin, in); !errors.Is(err, app.ErrDenied) {
		t.Fatal("self-delegation", err)
	}
	in.MemberID = one.ID
	limit, err := h.s.Delegate(h.admin, in)
	if err != nil || limit.Version != 1 {
		t.Fatal(limit, err)
	}
	if _, err := h.s.Authorization(ctx); !errors.Is(err, app.ErrDenied) {
		t.Fatal("limit gave execution rights", err)
	}
	for _, stored := range h.snapshot(t).Limits {
		if stored.ID == limit.ID && stored.Version == limit.Version && !stored.Automatic && !stored.Revoked {
			return
		}
	}
	t.Fatal("missing manual envelope version")
}

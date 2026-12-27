package host

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/app"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
)

func TestSpaceDetailDoesNotSwitchSession(t *testing.T) {
	h := rolesFixture(t)
	east, err := h.s.Me(h.admin)
	if err != nil {
		t.Fatal(err)
	}
	other, _ := h.account(t, "twin")
	west, err := h.s.CreateSpace(h.admin, api.CreateSpace{Name: east.Space.Name, Slug: "west"})
	if err != nil {
		t.Fatal(err)
	}
	w := mustLogin(t, h.s, west.Slug, h.owner.Handle, testSecret)
	twin, err := h.s.AddMember(w, api.AddMember{Handle: other.Handle, DisplayName: other.DisplayName, Kind: "person", InitialPassword: testSecret})
	if err != nil {
		t.Fatal(err)
	}
	c := h.server(t)
	_, cookie := c.send("/api/v1/login", api.Login{Space: "east", Handle: h.owner.Handle, Password: testSecret}, "", 200)
	const path = "/api/v1/spaces/detail"
	for _, test := range []struct {
		space            api.Space
		include, exclude api.Member
	}{{east.Space, other, twin}, {west, twin, other}} {
		raw, _ := c.send(path, api.SpaceDetailQuery{ID: test.space.ID}, cookie, 200)
		var got api.SpaceDetail
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatal(err)
		}
		if !got.CanListMembers || !got.CanRename || got.Space != test.space ||
			!slices.ContainsFunc(got.Members, func(m api.Member) bool { return m.ID == test.include.ID }) ||
			strings.Contains(string(raw), test.exclude.ID) || strings.Contains(string(raw), "canResetPassword") {
			t.Fatal(got)
		}
	}
	for _, id := range []string{"", "missing", twin.ID} {
		c.send(path, api.SpaceDetailQuery{ID: id}, cookie, 403)
	}
	raw, _ := c.send("/api/v1/me", nil, cookie, 200)
	var current api.Account
	if err := json.Unmarshal(raw, &current); err != nil || current.Space != east.Space || current.Member.ID != h.owner.ID {
		t.Fatal("changed active membership", err)
	}
}

func TestSpaceDetailBothDirectories(t *testing.T) {
	h := rolesFixture(t)
	manager, ctx := h.account(t, "planner")
	if _, err := h.s.SpaceDetail(ctx, api.SpaceDetailQuery{ID: "missing"}); !errors.Is(err, app.ErrDenied) {
		t.Fatal(err)
	}
	platform := h.bind(t, manager, h.builtin(t, "platform_admin"), domain.Whole)
	space, err := h.s.CreateSpace(ctx, api.CreateSpace{Name: "隔离", Slug: "isolated"})
	if err != nil {
		t.Fatal(err)
	}
	query := api.SpaceDetailQuery{ID: space.ID}
	check := func(rename, roster bool) {
		t.Helper()
		got, err := h.s.SpaceDetail(ctx, query)
		if err != nil || got.Space != space || got.CanRename != rename || got.CanListMembers != roster || (len(got.Members) > 0) != roster {
			t.Fatalf("rename=%v roster=%v, got %+v %v", rename, roster, got, err)
		}
	}
	// The creator is a target space administrator but lacks the source
	// directory. A platform administrator without target membership cannot
	// distinguish this ID from one which does not exist.
	check(true, false)
	if _, err := h.s.SpaceDetail(h.admin, query); !errors.Is(err, app.ErrDenied) {
		t.Fatal(err)
	}
	directory := h.bind(t, manager, h.create(t, "人员目录", "iam.members"), domain.Whole)
	check(true, true)
	if err := h.s.Withdraw(h.admin, withdraw(directory)); err != nil {
		t.Fatal(err)
	}
	check(true, false)
	h.bind(t, manager, h.builtin(t, "space_admin"), domain.Whole)
	check(true, true)
	if err := h.s.InstallRoot(t.Context(), testSecret, true); err != nil {
		t.Fatal(err)
	}
	root := mustLogin(t, h.s, space.Slug, "root", testSecret)
	west := mustLogin(t, h.s, space.Slug, manager.Handle, testSecret+"-rotated")
	target, err := h.s.Me(west)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := h.s.Authorization(root)
	if err != nil {
		t.Fatal(err)
	}
	state := func() app.SessionVersion {
		t.Helper()
		v, err := h.s.SessionState(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	before := state()
	// A different member's data in the target must not invalidate the
	// source session, even when our own admin rights are current.
	if _, err := h.s.AddMember(root, api.AddMember{Kind: "device", Handle: "unrelated", DisplayName: "其他空间设备"}); err != nil {
		t.Fatal(err)
	}
	if state() != before {
		t.Fatal("unrelated roster change disclosed")
	}
	for _, b := range snapshot.Bindings {
		if b.MemberID == target.Member.ID && !b.Revoked {
			if err := h.s.Withdraw(root, withdraw(b)); err != nil {
				t.Fatal(err)
			}
		}
	}
	check(false, false)
	inactive := state()
	if inactive == before {
		t.Fatal("target administration lost without invalidation")
	}
	for _, r := range snapshot.Roles {
		if r.Builtin != "space_admin" {
			continue
		}
		in := grant(target.Member, r, domain.Whole)
		in.StartsAt = h.now.Add(time.Minute).UnixMilli()
		in.EndsAt = h.now.Add(2 * time.Minute).UnixMilli()
		if _, err := h.s.Grant(root, in); err != nil {
			t.Fatal(err)
		}
	}
	if state() != inactive {
		t.Fatal("future target grant disclosed")
	}
	h.now = h.now.Add(time.Minute)
	if state() == inactive {
		t.Fatal("target grant start was missed")
	}
	check(true, true)
	h.now = h.now.Add(time.Minute)
	check(false, false)
	if state() != inactive {
		t.Fatal("target grant expiry was missed")
	}
	if err := h.s.RenameSpace(ctx, api.RenameSpace{ID: space.ID, Previous: space.Name, Name: "不允许"}); !errors.Is(err, app.ErrDenied) {
		t.Fatal(err)
	}
	if err := h.s.UpdateMember(root, api.UpdateMember{ID: target.Member.ID, Revision: target.Member.Revision}); err != nil {
		t.Fatal(err)
	}
	if state() == inactive {
		t.Fatal("disabled membership still displayed")
	}
	if _, err := h.s.SpaceDetail(ctx, query); !errors.Is(err, app.ErrDenied) {
		t.Fatal(err)
	}
	if err := h.s.Withdraw(h.admin, withdraw(platform)); err != nil {
		t.Fatal(err)
	}
	source, err := h.s.Me(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.s.SpaceDetail(ctx, api.SpaceDetailQuery{ID: source.Space.ID}); !errors.Is(err, app.ErrDenied) {
		t.Fatal(err)
	}
}

func TestMemberPreviewPasswordBoundary(t *testing.T) {
	_, s, admin := withOwner(t)
	target, err := s.AddMember(admin, api.AddMember{Handle: "newperson", DisplayName: "新同事", Kind: "person", InitialPassword: testSecret})
	if err != nil || !target.PasswordChangeRequired {
		t.Fatal(target, err)
	}
	check := func(wait bool) int64 {
		t.Helper()
		me, err := s.Me(admin)
		if err != nil {
			t.Fatal(err)
		}
		list, err := s.Members(admin)
		if err != nil || !slices.ContainsFunc(list, func(m api.Member) bool {
			return m.ID == target.ID && m.Enabled && m.PasswordChangeRequired == wait
		}) {
			t.Fatal(list, err)
		}
		got, err := s.EffectivePermissions(admin, api.PermissionQuery{MemberID: target.ID})
		if wait {
			if !errors.Is(err, app.ErrDenied) || len(got) != 0 {
				t.Fatal("temporary password granted permission preview", err)
			}
		} else if err != nil || len(got) != 1 || got[0].MemberID != target.ID || len(got[0].Permissions) != 0 {
			t.Fatal(got, err)
		}
		return me.Revision
	}
	before := check(true)
	first := mustLogin(t, s, "east", target.Handle, testSecret)
	const next = testSecret + "-new"
	if err := s.ChangePassword(first, api.PasswordChange{Current: testSecret, Next: next}); err != nil {
		t.Fatal(err)
	}
	ready := check(false)
	if ready != before+1 {
		t.Fatal("directory not invalidated exactly once", before, ready)
	}
	normal := mustLogin(t, s, "east", target.Handle, next)
	if err := s.ChangePassword(normal, api.PasswordChange{Current: next, Next: next + "-again"}); err != nil {
		t.Fatal(err)
	}
	if check(false) != ready {
		t.Fatal("ordinary password rotation changed other members' directory")
	}
}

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
	for _, b := range snapshot.Bindings {
		if b.MemberID == target.Member.ID && !b.Revoked {
			if err := h.s.Withdraw(root, withdraw(b)); err != nil {
				t.Fatal(err)
			}
		}
	}
	check(false, false)
	if err := h.s.RenameSpace(ctx, api.RenameSpace{ID: space.ID, Previous: space.Name, Name: "不允许"}); !errors.Is(err, app.ErrDenied) {
		t.Fatal(err)
	}
	if err := h.s.UpdateMember(root, api.UpdateMember{ID: target.Member.ID, Revision: target.Member.Revision}); err != nil {
		t.Fatal(err)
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

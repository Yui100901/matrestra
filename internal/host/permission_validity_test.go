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

func TestSpacePermissionValidity(t *testing.T) {
	h := rolesFixture(t)
	reader, ctx := h.account(t, "time-inspector")
	target, _ := h.account(t, "time-subject")
	h.bind(t, reader, h.create(t, "试算成员", "iam.members", "iam.effective_read"), domain.Whole)
	if _, err := h.s.Authorization(ctx); !errors.Is(err, app.ErrDenied) {
		t.Fatal("inspector can read the grant directory", err)
	}
	start := h.now
	at := func(offset time.Duration) int64 { return start.Add(offset).UnixMilli() }
	timed := func(role api.Role, scope api.Scope, from, to time.Duration) api.Binding {
		t.Helper()
		in := grant(target, role, scope)
		if from > 0 {
			in.StartsAt = at(from)
		}
		in.EndsAt = at(to)
		b, err := h.s.Grant(h.admin, in)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}

	// Neither a hidden object nor a future role supplies a deadline.
	hidden := timed(h.create(t, "不可见项目", "notes.logs"), scopeA, 0, time.Second)
	future := timed(h.create(t, "将来的角色查看", "iam.roles"), domain.Whole, 10*time.Second, 12*time.Second)
	audit := h.create(t, "审计查询", "platform.audit")
	timed(audit, domain.Whole, 0, 2*time.Second)
	h.bind(t, target, audit, domain.Whole)
	timed(h.create(t, "临时审计", "platform.audit"), domain.Whole, 0, time.Second)
	check := func(expected int64, permissions ...string) {
		t.Helper()
		rows, err := h.s.EffectivePermissions(ctx, api.PermissionQuery{MemberID: target.ID})
		if err != nil || len(rows) != 1 || len(rows[0].Objects) != 0 {
			t.Fatal("invalid preview", err, rows)
		}
		slices.Sort(permissions)
		if !slices.Equal(rows[0].Permissions, permissions) {
			t.Fatal("unexpected permissions", rows[0].Permissions)
		}
		raw, err := json.Marshal(rows[0])
		if err != nil {
			t.Fatal(err)
		}
		if rows[0].SpaceValidUntil != expected || expected == 0 && strings.Contains(string(raw), `"spaceValidUntil"`) {
			t.Fatalf("expected visible deadline %d, got %s", expected, raw)
		}
		for _, private := range []string{hidden.ID, hidden.RoleID, future.ID, future.RoleID, "notes.logs", scopeA.Object} {
			if strings.Contains(string(raw), private) {
				t.Fatal("preview leaked a hidden binding")
			}
		}
	}
	check(0, "platform.audit")

	// Count the longest still-live source for each permission, including
	// multiple bindings of one role and grants through a second role.
	read := h.create(t, "短期阅读", "notes.read")
	timed(read, domain.Whole, 0, time.Second)
	timed(read, domain.Whole, 0, 5*time.Second)
	check(at(5*time.Second), "notes.read", "platform.audit")
	write := h.create(t, "短期编辑", "notes.read", "notes.write")
	timed(write, domain.Whole, 0, 3*time.Second)
	timed(h.create(t, "额外阅读", "notes.read"), domain.Whole, 0, 7*time.Second)
	check(at(3*time.Second), "notes.read", "notes.write", "platform.audit")
	h.now = start.Add(3 * time.Second)
	check(at(7*time.Second), "notes.read", "platform.audit")
	h.toggle(t, false)
	check(0, "platform.audit")
	h.toggle(t, true)
	check(at(7*time.Second), "notes.read", "platform.audit")
	h.now = start.Add(7 * time.Second)
	check(0, "platform.audit")
}

func TestObjectOnlyPreviewOmitsSpaceValidity(t *testing.T) {
	h := rolesFixture(t)
	member, ctx := h.account(t, "time-preview")
	read := h.create(t, "本人试算", "iam.effective_read")
	h.bind(t, member, read, domain.Whole)
	h.bind(t, member, h.builtin(t, "developer"), scopeA)
	g := grant(member, h.create(t, "临时阅读", "notes.read"), domain.Whole)
	g.EndsAt = h.now.Add(time.Minute).UnixMilli()
	b, err := h.s.Grant(h.admin, g)
	if err != nil {
		t.Fatal(err)
	}
	mine, err := h.s.Capabilities(ctx)
	if err != nil || mine.SpaceValidUntil != g.EndsAt || !slices.Contains(mine.Permissions, "notes.read") {
		t.Fatal("missing space deadline", mine, err)
	}
	target := h.ref(t, "alpha")
	rows, err := h.s.EffectivePermissions(ctx, api.PermissionQuery{Target: &target})
	if err != nil || len(rows) != 1 || len(rows[0].Objects) != 1 || len(rows[0].Permissions) != 0 || rows[0].SpaceValidUntil != 0 {
		t.Fatal("unrelated space information in resource preview", rows, err)
	}
	if err := h.s.Withdraw(h.admin, withdraw(b)); err != nil {
		t.Fatal(err)
	}
	mine, err = h.s.Capabilities(ctx)
	if err != nil || mine.SpaceValidUntil != 0 || slices.Contains(mine.Permissions, "notes.read") {
		t.Fatal("revoked source still visible", mine, err)
	}
}

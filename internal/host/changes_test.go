package host

import (
	"encoding/json"
	"errors"
	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/app"
	"reflect"
	"slices"
	"testing"
	"time"
)

func (h *roleLab) plan(t *testing.T, c api.RoleChange) (api.ChangeImpact, api.ConfirmChange) {
	t.Helper()
	before := h.snapshot(t)
	c.Revision = before.Revision
	impact, err := h.s.PreviewChange(h.admin, c)
	if err != nil || impact.Token == "" || impact.ExpiresAt <= h.now.UnixMilli() {
		t.Fatal(impact, err)
	}
	if !reflect.DeepEqual(h.snapshot(t), before) {
		t.Fatal("preview changed durable state")
	}
	return impact, api.ConfirmChange{Change: c, Token: impact.Token, ExpiresAt: impact.ExpiresAt}
}

func TestUnassignedRoleImpactHasEmptyCollections(t *testing.T) {
	h := rolesFixture(t)
	update := revision(h.create(t, "待分配", "notes.logs"))
	update.Name = "改名"
	impact, _ := h.plan(t, api.RoleChange{Update: &update})
	if impact.Members == nil || impact.Affected == nil || impact.Remaining == nil || impact.Added == nil || impact.Removed == nil || impact.Reviews == nil {
		t.Fatal("empty impact fields must be arrays")
	}
}

func TestChangePreviewFencesAndReplay(t *testing.T) {
	h := rolesFixture(t)
	create := api.RoleCreate{Name: "查看 A", Permissions: []string{"notes.logs"}}
	impact, in := h.plan(t, api.RoleChange{Create: &create})
	if !slices.Equal(impact.Added, create.Permissions) || len(impact.Members) != 0 {
		t.Fatal(impact)
	}
	changed := in
	changed.Change.Create = &api.RoleCreate{Name: "替换", Permissions: create.Permissions}
	if _, err := h.s.ApplyChange(h.admin, changed); !errors.Is(err, app.ErrConflict) {
		t.Fatal("command substitution", err)
	}
	other := mustLogin(t, h.s, "east", "admin", testSecret)
	if _, err := h.s.ApplyChange(other, in); !errors.Is(err, app.ErrConflict) {
		t.Fatal("wrong session", err)
	}
	mixed := in.Change
	mixed.Grant = &api.Grant{}
	if _, err := h.s.PreviewChange(h.admin, mixed); !errors.Is(err, app.ErrInvalid) {
		t.Fatal(err)
	}
	h.now = h.now.Add(2 * time.Minute)
	if _, err := h.s.ApplyChange(h.admin, in); !errors.Is(err, app.ErrConflict) {
		t.Fatal("expiration", err)
	}
	_, in = h.plan(t, in.Change)
	results := make(chan error, 2)
	for range 2 {
		go func() { _, err := h.s.ApplyChange(h.admin, in); results <- err }()
	}
	var success int
	for range 2 {
		if err := <-results; err == nil {
			success++
		} else if !errors.Is(err, app.ErrConflict) {
			t.Fatal(err)
		}
	}
	if success != 1 {
		t.Fatal("concurrent replay", success)
	}
}

func TestChangePreviewRoleGrantAndWithdrawal(t *testing.T) {
	h := rolesFixture(t)
	m, _ := h.account(t, "planner")
	source := h.builtin(t, "developer")
	original := h.bind(t, m, source, scopeB)
	impact, in := h.plan(t, api.RoleChange{Copy: &api.RoleCopy{ID: source.ID, Revision: source.Revision, Name: "资源组"}})
	if len(impact.Members) != 0 || len(impact.Affected) != 0 {
		t.Fatal(impact)
	}
	receipt, err := h.s.ApplyChange(h.admin, in)
	if err != nil || receipt.RoleID == "" {
		t.Fatal(receipt, err)
	}
	var copy api.Role
	for _, r := range h.snapshot(t).Roles {
		if r.ID == receipt.RoleID {
			copy = r
		}
	}
	g := grant(m, copy, scopeA)
	impact, in = h.plan(t, api.RoleChange{Grant: &g})
	if !slices.Equal(impact.Members, []string{m.ID}) || !slices.Equal(impact.Remaining, []string{original.ID}) {
		t.Fatal(impact)
	}
	result, err := h.s.ApplyChange(h.admin, in)
	if err != nil || result.BindingID == "" {
		t.Fatal(err)
	}
	update := revision(copy)
	update.Permissions = []string{"notes.deploy"}
	impact, in = h.plan(t, api.RoleChange{Update: &update})
	if !slices.Equal(impact.Affected, []string{result.BindingID}) || !slices.Equal(impact.Added, update.Permissions) || !slices.Equal(impact.Removed, copy.Permissions) {
		t.Fatal(impact)
	}
	h.create(t, "其他人已提交")
	if _, err := h.s.ApplyChange(h.admin, in); !errors.Is(err, app.ErrConflict) {
		t.Fatal(err)
	}
	_, in = h.plan(t, in.Change)
	if _, err := h.s.ApplyChange(h.admin, in); err != nil {
		t.Fatal(err)
	}
	c := h.server(t)
	_, admin := c.send("/api/v1/login", api.Login{Space: "east", Handle: "admin", Password: testSecret}, "", 200)
	change := api.RoleChange{Revision: h.snapshot(t).Revision, Withdraw: &api.Withdrawal{ID: result.BindingID, Revision: 1}}
	raw, _ := c.send("/api/v1/iam/changes/preview", change, admin, 200)
	if err := json.Unmarshal(raw, &impact); err != nil || !slices.Equal(impact.Remaining, []string{original.ID}) || !slices.Equal(impact.Removed, update.Permissions) {
		t.Fatal(err, impact)
	}
	cmd := api.ConfirmChange{Change: change, Token: impact.Token, ExpiresAt: impact.ExpiresAt}
	c.send("/api/v1/iam/changes/apply", cmd, admin, 200)
	c.send("/api/v1/iam/changes/apply", cmd, admin, 409)
}

func TestChangePreviewIncludesOpenReviews(t *testing.T) {
	h := reviewFixture(t)
	pending := h.pending(t)
	change := api.RoleChange{Withdraw: &api.Withdrawal{ID: h.request.ID, Revision: h.request.Revision}}
	impact, in := h.plan(t, change)
	if !slices.Equal(impact.Reviews, []api.ReviewRef{pending.ReviewRef}) {
		t.Fatal(impact)
	}
	approved, err := h.s.ApproveReview(h.reviewer, pending.ReviewRef)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.s.ApplyChange(h.admin, in); !errors.Is(err, app.ErrConflict) {
		t.Fatal("approval not fenced", err)
	}
	impact, in = h.plan(t, change)
	if !slices.Equal(impact.Reviews, []api.ReviewRef{approved.ReviewRef}) {
		t.Fatal(impact)
	}
	if _, err := h.s.ApplyChange(h.admin, in); err != nil {
		t.Fatal(err)
	}
	if _, err := h.s.ExecuteReview(h.applicant, approved.ReviewRef); !errors.Is(err, app.ErrDenied) {
		t.Fatal(err)
	}
}

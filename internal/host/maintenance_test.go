package host

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ai"
	"github.com/Yui100901/matrestra/internal/modules/engine"
	"github.com/Yui100901/matrestra/internal/modules/iam/app"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	"github.com/Yui100901/matrestra/internal/modules/vault"
)

func recoverMember(t *testing.T, h *roleLab, m api.Member, temporary string) api.MemberPasswordApply {
	t.Helper()
	change := api.MemberPassword{ID: m.ID, Revision: m.Revision, Temporary: temporary}
	ticket, err := h.s.ReviewMemberPassword(h.admin, api.MemberPasswordReview{Change: change, Proof: api.Proof{Password: testSecret}})
	if err != nil {
		t.Fatal(err)
	}
	return api.MemberPasswordApply{Change: change, Token: ticket.Token}
}

func TestMemberRecoveryAndNames(t *testing.T) {
	h := rolesFixture(t)
	m, session := h.account(t, "ordinary")
	second := mustLogin(t, h.s, "east", m.Handle, operatorProof().Password)
	update := api.RenameMember{ID: m.ID, Revision: m.Revision, Previous: m.DisplayName, DisplayName: "新显示名称"}
	if err := h.s.RenameMember(session, update); !errors.Is(err, app.ErrDenied) {
		t.Fatal("ordinary rename", err)
	}
	if err := h.s.RenameMember(h.admin, update); err != nil {
		t.Fatal(err)
	}
	if err := h.s.RenameMember(h.admin, update); !errors.Is(err, app.ErrConflict) {
		t.Fatal("stale previous name", err)
	}
	me, err := h.s.Me(session)
	if err != nil || me.Member.ID != m.ID || me.Member.Handle != m.Handle || me.Member.DisplayName != update.DisplayName || me.Member.Revision != m.Revision {
		t.Fatal("rename invalidated identity", me.Member, err)
	}
	rename := api.RenameSpace{ID: me.Space.ID, Previous: me.Space.Name, Name: "东部工作区"}
	if err := h.s.RenameSpace(session, rename); !errors.Is(err, app.ErrDenied) {
		t.Fatal("ordinary space rename", err)
	}
	if err := h.s.RenameSpace(h.admin, rename); err != nil {
		t.Fatal(err)
	}
	if err := h.s.RenameSpace(h.admin, rename); !errors.Is(err, app.ErrConflict) {
		t.Fatal("stale space", err)
	}
	me, err = h.s.Me(session)
	if err != nil || me.Space.Name != rename.Name || me.Spaces[0] != me.Space || me.Space.Slug != "east" {
		t.Fatal("space projection", me.Space, err)
	}
	temporary := testSecret + "-one-time"
	apply := recoverMember(t, h, m, temporary)
	tampered := apply
	tampered.Change.Temporary += "-substitution"
	if err := h.s.ApplyMemberPassword(h.admin, tampered); !errors.Is(err, app.ErrConflict) {
		t.Fatal("unbound secret", err)
	}
	if err := h.s.ApplyMemberPassword(h.admin, apply); err != nil {
		t.Fatal(err)
	}
	if err := h.s.ApplyMemberPassword(h.admin, apply); err == nil {
		t.Fatal("reused ticket")
	}
	for _, ctx := range []context.Context{session, second} {
		if _, err := h.s.Me(ctx); !errors.Is(err, app.ErrSession) {
			t.Fatal("old session", err)
		}
	}
	sign := func(password string) (string, error) {
		return h.s.Login(t.Context(), api.Login{Space: "east", Handle: m.Handle, Password: password})
	}
	if _, err := sign(operatorProof().Password); !errors.Is(err, app.ErrSession) {
		t.Fatal("old password", err)
	}
	type result struct {
		token string
		err   error
	}
	results := make(chan result, 2)
	for range 2 {
		go func() {
			token, err := sign(temporary)
			results <- result{token, err}
		}()
	}
	var limited context.Context
	for range 2 {
		r := <-results
		if r.err == nil && r.token != "" && limited == nil {
			limited = app.WithSession(t.Context(), r.token)
		} else if !errors.Is(r.err, app.ErrSession) {
			t.Fatal("concurrent reuse", r.err)
		}
	}
	if limited == nil {
		t.Fatal("recovery unavailable")
	}
	me, err = h.s.Me(limited)
	if err != nil || !me.MustChange || len(me.Permissions)+len(me.Spaces) != 0 {
		t.Fatal("unrestricted recovery", me, err)
	}
	if _, err := h.s.Sessions(limited); !errors.Is(err, app.ErrDenied) {
		t.Fatal("session enumeration before rotation", err)
	}
	next := testSecret + "-recovered"
	if err := h.s.ChangePassword(limited, api.PasswordChange{Current: temporary, Next: next}); err != nil {
		t.Fatal(err)
	}
	if _, err := sign(temporary); !errors.Is(err, app.ErrSession) {
		t.Fatal("temporary password stayed valid", err)
	}
	if _, err := sign(next); err != nil {
		t.Fatal(err)
	}
	_, auditor, _ := h.operator(t, "auditReader", "platform.audit")
	records, err := h.s.Audit(auditor)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(records)
	if strings.Contains(string(raw), temporary) || strings.Contains(string(raw), apply.Token) {
		t.Fatal("recovery material retained")
	}
	for _, action := range []string{"members.rename", "space.rename", "members.password.reset"} {
		if !slices.ContainsFunc(records, func(e api.AuditEntry) bool { return e.Action == action && e.Outcome == "ok" }) {
			t.Fatal("missing audit", action)
		}
	}
}

func TestMemberRecoveryProtectsControlDuties(t *testing.T) {
	h := featureFixture(t, vault.Bundle, engine.Bundle, ai.Bundle)
	ordinary, _, _ := h.operator(t, "user", "ai.use")
	pending := recoverMember(t, h, ordinary, testSecret+"-temporary")
	h.bind(t, ordinary, h.create(t, "复核人", "ai.use", "ai.review"), domain.Whole)
	if err := h.s.ApplyMemberPassword(h.admin, pending); !errors.Is(err, app.ErrDenied) {
		t.Fatal("recovery ticket outlived appointment of reviewer", err)
	}
	manager, _, _ := h.operator(t, "policy", "ai.use", "ai.configure")
	for _, m := range []api.Member{ordinary, manager} {
		_, err := h.s.ReviewMemberPassword(h.admin, api.MemberPasswordReview{Change: api.MemberPassword{
			ID: m.ID, Revision: m.Revision, Temporary: testSecret + "-new"}, Proof: api.Proof{Password: testSecret}})
		if !errors.Is(err, app.ErrDenied) {
			t.Fatal("protected duty", m.Handle, err)
		}
	}
	members, err := h.s.Members(h.admin)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range members {
		if m.CanResetPassword {
			t.Fatal("directory exposed recovery", m.Handle)
		}
	}
}

func TestMemberRecoveryBoundaries(t *testing.T) {
	h := rolesFixture(t)
	if err := h.s.InstallRoot(t.Context(), testSecret, true); err != nil {
		t.Fatal(err)
	}
	root := mustLogin(t, h.s, "east", "root", testSecret)
	installer, err := h.s.Me(root)
	if err != nil {
		t.Fatal(err)
	}
	person, _ := h.account(t, "helper")
	manager, delegated, _ := h.operator(t, "editor", "iam.members")
	reviewer, _ := h.account(t, "reviewer")
	h.bind(t, reviewer, h.builtin(t, "approver"), domain.Whole)
	service, err := h.s.AddMember(h.admin, api.AddMember{Kind: "automation", Handle: "machine", DisplayName: "机器"})
	if err != nil {
		t.Fatal(err)
	}
	west, err := h.s.CreateSpace(h.admin, api.CreateSpace{Slug: "west", Name: "西部"})
	if err != nil {
		t.Fatal(err)
	}
	owner := mustLogin(t, h.s, "west", "admin", testSecret)
	foreign, err := h.s.AddMember(owner, api.AddMember{Kind: "person", Handle: "other", DisplayName: "其他空间", InitialPassword: testSecret})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.s.RenameSpace(h.admin, api.RenameSpace{ID: west.ID, Previous: west.Name, Name: "新西部"}); err != nil {
		t.Fatal(err)
	}
	for _, blocked := range []api.Member{installer.Member, foreign} {
		if err := h.s.RenameMember(h.admin, api.RenameMember{ID: blocked.ID, Previous: blocked.DisplayName, Revision: blocked.Revision, DisplayName: "冒名"}); !errors.Is(err, app.ErrDenied) {
			t.Fatal("protected name", blocked.Handle, err)
		}
	}
	for _, tc := range []struct {
		actor    context.Context
		password string
		target   api.Member
	}{
		{h.admin, testSecret, installer.Member}, {root, testSecret, h.owner}, {h.admin, testSecret, h.owner},
		{h.admin, testSecret, manager}, {h.admin, testSecret, reviewer}, {h.admin, testSecret, service},
		{h.admin, testSecret, foreign}, {delegated, operatorProof().Password, person},
	} {
		_, err := h.s.ReviewMemberPassword(tc.actor, api.MemberPasswordReview{Change: api.MemberPassword{
			ID: tc.target.ID, Revision: tc.target.Revision, Temporary: testSecret + "-recovery"}, Proof: api.Proof{Password: tc.password}})
		if !errors.Is(err, app.ErrDenied) {
			t.Fatal("reset protected identity", tc.target.Handle, err)
		}
	}
	members, err := h.s.Members(h.admin)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range members {
		if v.CanResetPassword != (v.ID == person.ID) {
			t.Fatal("directory hint", v.Handle)
		}
	}
	ticket := recoverMember(t, h, person, testSecret+"-expire")
	if err := h.s.ApplyMemberPassword(h.admin, ticket); err != nil {
		t.Fatal(err)
	}
	h.now = h.now.Add(24 * time.Hour)
	if _, err := h.s.Login(t.Context(), api.Login{Space: "east", Handle: person.Handle, Password: ticket.Change.Temporary}); !errors.Is(err, app.ErrSession) {
		t.Fatal("expired recovery", err)
	}
}

package host

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/app"
	"github.com/Yui100901/matrestra/internal/platform/lifecycle"
)

const testSecret = "synth-passphrase-1930"

func fixtureInput(code string) api.Bootstrap {
	return api.Bootstrap{Space: "east", Name: "东侧", Handle: "admin", DisplayName: "管理员", Password: testSecret, Code: code, Business: []string{}}
}

func mustLogin(t *testing.T, s *app.Service, space, handle, password string) context.Context {
	t.Helper()
	token, err := s.Login(t.Context(), api.Login{Space: space, Handle: handle, Password: password})
	if err != nil || token == "" {
		t.Fatal(err)
	}
	return app.WithSession(t.Context(), token)
}
func newAccounts(t *testing.T, h *lab) *app.Service {
	t.Helper()
	s, err := app.New(h.bus, h.bundles)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Prepare(t.Context()); err != nil {
		t.Fatal(err)
	}
	return s
}

func withOwner(t *testing.T) (*lab, *app.Service, context.Context) {
	t.Helper()
	h := newLab(t)
	s := newAccounts(t, h)
	code, err := s.IssueCode(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Bootstrap(t.Context(), fixtureInput(code)); err != nil {
		t.Fatal(err)
	}
	return h, s, mustLogin(t, s, "east", "admin", testSecret)
}

func TestOneTimeBootstrap(t *testing.T) {
	ctx := t.Context()
	h := newLab(t)
	s := newAccounts(t, h)
	old, err := s.IssueCode(ctx)
	if err != nil {
		t.Fatal(err)
	}
	h.now = h.now.Add(app.CodeLifetime)
	if err := s.Bootstrap(ctx, fixtureInput(old)); !errors.Is(err, app.ErrClosed) {
		t.Fatal("expired", err)
	}
	code, err := s.IssueCode(ctx)
	if err != nil {
		t.Fatal(err)
	}
	in := fixtureInput(code)
	in.Business = nil
	if err := s.Bootstrap(ctx, in); !errors.Is(err, app.ErrInvalid) {
		t.Fatal("implicit choice accepted")
	}
	in.Business = []string{"audit_viewer"}
	result := make(chan error, 8)
	for range cap(result) {
		go func() { result <- s.Bootstrap(ctx, in) }()
	}
	success := 0
	for range cap(result) {
		err := <-result
		if err == nil {
			success++
		} else if !errors.Is(err, app.ErrClosed) && !errors.Is(err, app.ErrLimit) {
			t.Fatal(err)
		}
	}
	if success != 1 {
		t.Fatalf("successes %d", success)
	}
	if _, err := s.IssueCode(ctx); !errors.Is(err, app.ErrClosed) {
		t.Fatal("reissued", err)
	}
	if err := s.Bootstrap(ctx, in); !errors.Is(err, app.ErrClosed) {
		t.Fatal("replayed", err)
	}
	if info, err := s.Setup(ctx); err != nil || info.Ready || !info.Initialized {
		t.Fatal(info, err)
	}
	account, err := s.Me(mustLogin(t, s, "east", "admin", testSecret))
	if err != nil || !slices.Contains(account.Permissions, "platform.audit") {
		t.Fatal(account, err)
	}
	var grants, logs int
	if err := h.db.Read().QueryRow("SELECT count(*) FROM role_bindings").Scan(&grants); err != nil || grants != 3 {
		t.Fatal(grants, err)
	}
	if err := h.db.Read().QueryRow("SELECT count(*) FROM audit_records WHERE action='binding.initial' AND outcome='ok'").Scan(&logs); err != nil || logs != 3 {
		t.Fatal(logs, err)
	}
}

func TestAccountViewKey(t *testing.T) {
	_, s, admin := withOwner(t)
	view := func(ctx context.Context) api.Account {
		t.Helper()
		a, err := s.Me(ctx)
		if err != nil || len(a.ViewKey) != 32 {
			t.Fatal("missing view key", err)
		}
		return a
	}
	first := view(admin)
	if view(admin).ViewKey != first.ViewKey {
		t.Fatal("reloading the same session lost its filter namespace")
	}
	second := view(mustLogin(t, s, "east", "admin", testSecret))
	if second.Member.ID != first.Member.ID || second.ViewKey == first.ViewKey {
		t.Fatal("independent logins shared a view key")
	}
	sessions, err := s.Sessions(admin)
	if err != nil || len(sessions) != 2 {
		t.Fatal(err)
	}
	for _, item := range sessions {
		if item.ID == first.ViewKey || item.ID == second.ViewKey {
			t.Fatal("view key reused a session management identifier")
		}
	}
	west, err := s.CreateSpace(admin, api.CreateSpace{Slug: "west", Name: "西侧"})
	if err != nil {
		t.Fatal(err)
	}
	switchTo := func(ctx context.Context, space string) context.Context {
		t.Helper()
		cookie, err := s.Switch(ctx, api.SwitchSpace{ID: space})
		if err != nil {
			t.Fatal(err)
		}
		return app.WithSession(t.Context(), cookie)
	}
	other := switchTo(admin, west.ID)
	if view(other).ViewKey == first.ViewKey {
		t.Fatal("a different space retained a view key")
	}
	back := view(switchTo(other, first.Space.ID))
	if back.Member.ID != first.Member.ID || back.ViewKey == first.ViewKey || back.ViewKey == second.ViewKey {
		t.Fatal("switching back restored an obsolete filter namespace")
	}
}

func TestAccountSpaces(t *testing.T) {
	h, s, admin := withOwner(t)
	east, err := s.Me(admin)
	if err != nil || len(east.Spaces) != 1 || slices.Contains(east.Permissions, "platform.audit") {
		t.Fatal(err, east)
	}
	if err := s.UpdateMember(admin, api.UpdateMember{ID: east.Member.ID, Revision: 1}); !errors.Is(err, app.ErrLastAdmin) {
		t.Fatal(err)
	}
	if _, err := s.AddMember(admin, api.AddMember{Kind: "person", DisplayName: "同名", Handle: "tester", InitialPassword: testSecret}); err != nil {
		t.Fatal(err)
	}
	west, err := s.CreateSpace(admin, api.CreateSpace{Name: "西侧", Slug: "west"})
	if err != nil {
		t.Fatal(err)
	}
	token, err := s.Switch(admin, api.SwitchSpace{ID: west.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Me(admin); !errors.Is(err, app.ErrSession) {
		t.Fatal("old session still active")
	}
	w := app.WithSession(t.Context(), token)
	acct, err := s.Me(w)
	if err != nil || acct.Space.ID != west.ID || len(acct.Spaces) != 2 || slices.Contains(acct.Permissions, "platform.modules") {
		t.Fatal(acct, err)
	}
	if err := s.UpdateMember(w, api.UpdateMember{ID: east.Member.ID, Revision: 1}); !errors.Is(err, app.ErrDenied) {
		t.Fatal("foreign member", err)
	}
	for _, kind := range []string{"person", "application", "automation", "device"} {
		input := api.AddMember{Kind: kind, DisplayName: "同名", Handle: "robot-" + kind}
		if kind == "person" {
			input.Handle = "tester"
			input.InitialPassword = testSecret
		}
		if _, err := s.AddMember(w, input); err != nil {
			t.Fatal(kind, err)
		}
		if _, err := s.AddMember(w, input); !errors.Is(err, app.ErrConflict) {
			t.Fatal("duplicate", err)
		}
	}
	list, err := s.Members(w)
	if err != nil || len(list) != 5 {
		t.Fatal(list, err)
	}
	var n int
	if err := h.db.Read().QueryRow("SELECT count(*) FROM principals").Scan(&n); err != nil || n != 6 {
		t.Fatal("orphan", n, err)
	}
	for _, space := range []string{"east", "west"} {
		tester := mustLogin(t, s, space, "tester", testSecret)
		me, err := s.Me(tester)
		if err != nil || me.Space.Slug != space || !me.MustChange || len(me.Permissions) != 0 || len(me.Spaces) != 0 {
			t.Fatal(err, me)
		}
		if _, err := s.Members(tester); !errors.Is(err, app.ErrDenied) {
			t.Fatal(err)
		}
	}
}

func TestRevocationAndAudit(t *testing.T) {
	h, s, admin := withOwner(t)
	target, err := s.AddMember(admin, api.AddMember{Kind: "person", Handle: "tester", DisplayName: "测试人员", InitialPassword: testSecret})
	if err != nil {
		t.Fatal(err)
	}
	token, err := s.Login(t.Context(), api.Login{Space: "east", Handle: "tester", Password: testSecret})
	if err != nil {
		t.Fatal(err)
	}
	first := app.WithSession(t.Context(), token)
	second := mustLogin(t, s, "east", "tester", testSecret)
	if _, err := s.Sessions(first); !errors.Is(err, app.ErrDenied) {
		t.Fatal("first password", err)
	}
	newSecret := "rotated-password-1940"
	if err := s.ChangePassword(first, api.PasswordChange{Current: testSecret, Next: newSecret}); err != nil {
		t.Fatal(err)
	}
	dead := func(ctx context.Context) {
		t.Helper()
		if _, err := s.Me(ctx); !errors.Is(err, app.ErrSession) {
			t.Fatal("session survived", err)
		}
	}
	dead(first)
	dead(second)
	login := func() context.Context { return mustLogin(t, s, "east", "tester", newSecret) }
	third := login()
	for _, call := range []func() error{
		func() error { _, err := s.Members(third); return err },
		func() error { _, err := s.AddMember(third, api.AddMember{}); return err },
		func() error { _, err := s.CreateSpace(third, api.CreateSpace{}); return err },
		func() error { _, err := s.Switch(third, api.SwitchSpace{ID: "unknown"}); return err },
	} {
		if !errors.Is(call(), app.ErrDenied) {
			t.Fatal("unbound member escalation")
		}
	}
	fourth := login()
	current, err := s.Sessions(third)
	if err != nil || len(current) != 2 {
		t.Fatal(err)
	}
	for _, v := range current {
		if !v.Current {
			if err := s.Revoke(admin, api.RevokeSession{ID: v.ID}); !errors.Is(err, app.ErrDenied) {
				t.Fatal("foreign revoke")
			}
			if err := s.Revoke(third, api.RevokeSession{ID: v.ID}); err != nil {
				t.Fatal(err)
			}
		}
	}
	dead(fourth)
	if err := s.Logout(third); err != nil {
		t.Fatal(err)
	}
	dead(third)
	fifth := login()
	if err := s.UpdateMember(admin, api.UpdateMember{ID: target.ID, Enabled: false, Revision: 1}); err != nil {
		t.Fatal(err)
	}
	dead(fifth)
	if _, err := s.Login(t.Context(), api.Login{Space: "east", Handle: "tester", Password: newSecret}); !errors.Is(err, app.ErrSession) {
		t.Fatal("disabled login")
	}
	if err := s.UpdateMember(admin, api.UpdateMember{ID: target.ID, Enabled: true, Revision: 1}); !errors.Is(err, app.ErrConflict) {
		t.Fatal("stale status")
	}
	if err := s.UpdateMember(admin, api.UpdateMember{ID: target.ID, Enabled: true, Revision: 2}); err != nil {
		t.Fatal(err)
	}
	dead(fifth)
	var log string
	if err := h.db.Read().QueryRow(`SELECT group_concat(space_id||actor||subject||target||cause||action||outcome) FROM audit_records`).Scan(&log); err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{token, testSecret, newSecret, "tester", "测试人员"} {
		if strings.Contains(log, value) {
			t.Fatal("audit leak")
		}
	}
	if !strings.Contains(log, "denied") {
		t.Fatal("no denial audit")
	}
	active := login()
	h.now = h.now.Add(app.SessionLifetime)
	dead(active)
}

func TestLimitAndResume(t *testing.T) {
	h, s, admin := withOwner(t)
	for i := range 6 {
		_, err := s.Login(t.Context(), api.Login{Space: "EAST", Handle: "ADMIN", Password: "incorrect"})
		want := app.ErrSession
		if i == 5 {
			want = app.ErrLimit
		}
		if !errors.Is(err, want) {
			t.Fatal(i, err)
		}
	}
	h.now = h.now.Add(time.Minute)
	_ = mustLogin(t, s, "east", "admin", testSecret)
	if err := h.db.Write(t.Context(), app.ExpireRestored); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Me(admin); !errors.Is(err, app.ErrSession) {
		t.Fatal("restored token survived")
	}
}

func TestRealModuleAuthorization(t *testing.T) {
	h, s, admin := withOwner(t)
	var who lifecycle.Identity
	err := h.db.Write(admin, func(ctx context.Context, tx *sql.Tx) error {
		var err error
		who, err = s.Authorize(ctx, tx, "platform.modules", "platform")
		return err
	})
	if err != nil || who.Space == "" || who.Subject == "" || who.Actor == "" {
		t.Fatal("identity", err)
	}
}

package host

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/app"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
)

func TestHTTPPasswordChangeRetiresPendingCredentials(t *testing.T) {
	h := rolesFixture(t)
	if err := h.s.ConfigureAuthenticator(h.keyFor(t, app.AuthenticatorKey)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.s.CreateSpace(h.admin, api.CreateSpace{Slug: "west", Name: "西部"}); err != nil {
		t.Fatal(err)
	}
	target, targetSession := h.account(t, "target")
	reset := recoverMember(t, h, target, testSecret+"-temporary")
	if _, err := h.s.BeginAuthenticator(h.admin, api.Proof{Password: testSecret}); err != nil {
		t.Fatal(err)
	}

	// Change the same principal's password from a different space. Neither
	// a valid ticket nor the other person's password proves the current one.
	c := h.server(t)
	c.secrets = append(c.secrets, testSecret, reset.Token)
	_, west := c.send("/api/v1/login", api.Login{Space: "west", Handle: "admin", Password: testSecret}, "", 200)
	const path = "/api/v1/me/password"
	const next = testSecret + "-new"
	for _, wrong := range []string{reset.Token, operatorProof().Password} {
		c.send(path, api.PasswordChange{Current: wrong, Next: next}, west, 403)
	}
	c.send(path, api.PasswordChange{Current: testSecret, Next: testSecret}, west, 400)
	c.send(path, api.PasswordChange{Current: testSecret, Next: next}, west, 200)
	c.send("/api/v1/me", nil, west, 401)
	if _, err := h.s.Me(h.admin); !errors.Is(err, app.ErrSession) {
		t.Fatal("other space session survived", err)
	}
	var pending int
	if err := h.db.Read().QueryRow(`SELECT (SELECT count(*) FROM iam_confirmations)
		+ (SELECT count(*) FROM iam_pending_authenticators)`).Scan(&pending); err != nil || pending != 0 {
		t.Fatal("pending credentials survived", pending, err)
	}
	east := mustLogin(t, h.s, "east", "admin", next)
	if err := h.s.ApplyMemberPassword(east, reset); !errors.Is(err, app.ErrDenied) {
		t.Fatal("new session inherited reset ticket", err)
	}
	if _, err := h.s.Me(targetSession); err != nil {
		t.Fatal("another principal was logged out", err)
	}
}

func TestHTTPMemberRecoveryTicket(t *testing.T) {
	h := rolesFixture(t)
	if err := h.s.ConfigureAuthenticator(h.keyFor(t, app.AuthenticatorKey)); err != nil {
		t.Fatal(err)
	}
	first, firstSession := h.account(t, "first")
	other, otherSession := h.account(t, "other")
	c := h.server(t)
	c.secrets = append(c.secrets, testSecret)
	login := api.Login{Space: "east", Handle: "admin", Password: testSecret}
	_, admin := c.send("/api/v1/login", login, "", 200)
	_, second := c.send("/api/v1/login", login, "", 200)
	code := func(seed string) string {
		t.Helper()
		v, err := totp.GenerateCode(seed, h.now)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	enroll := func(session, password string) string {
		t.Helper()
		raw, _ := c.send("/api/v1/me/authenticator/begin", api.Proof{Password: password}, session, 200)
		var enrollment api.Enrollment
		if err := json.Unmarshal(raw, &enrollment); err != nil || enrollment.Secret == "" {
			t.Fatal("missing enrollment", err)
		}
		c.secrets = append(c.secrets, enrollment.Secret)
		c.send("/api/v1/me/authenticator/enable", api.ActivateAuthenticator{Code: code(enrollment.Secret)}, session, 200)
		return enrollment.Secret
	}
	adminSeed := enroll(admin, testSecret)
	member := api.Login{Space: "east", Handle: first.Handle, Password: operatorProof().Password}
	_, original := c.send("/api/v1/login", member, "", 200)
	memberSeed := enroll(original, member.Password)

	const review = "/api/v1/iam/members/password/review"
	const apply = "/api/v1/iam/members/password/apply"
	in := api.MemberPasswordReview{
		Change: api.MemberPassword{ID: first.ID, Revision: first.Revision, Temporary: testSecret + "-new"},
		Proof:  api.Proof{Password: testSecret},
	}
	c.send(review, in, admin, 403)
	in.Proof.Code = code(adminSeed) // already consumed by enrollment
	c.send(review, in, second, 403)
	issue := func() api.MemberPasswordApply {
		t.Helper()
		h.now = h.now.Add(30 * time.Second)
		in.Proof.Code = code(adminSeed)
		raw, _ := c.send(review, in, admin, 200)
		var ticket api.Ticket
		if err := json.Unmarshal(raw, &ticket); err != nil || ticket.Token == "" || ticket.ExpiresAt != h.now.Add(2*time.Minute).UnixMilli() {
			t.Fatal("invalid reset ticket", err)
		}
		c.secrets = append(c.secrets, ticket.Token)
		return api.MemberPasswordApply{Change: in.Change, Token: ticket.Token}
	}
	cmd := issue()
	c.send(review, in, second, 403) // same time step, another session
	c.send(apply, api.MemberPasswordApply{Change: in.Change}, admin, 403)
	c.send(apply, cmd, second, 403)
	c.send(apply, cmd, admin, 401, "X-Matrestra-Space", "stale")
	swapped := cmd
	swapped.Change.ID = other.ID
	c.send(apply, swapped, admin, 409)
	h.now = h.now.Add(2 * time.Minute)
	c.send(apply, cmd, admin, 403)
	cmd = issue()
	c.send("/api/v1/me/confirmations/cancel", api.CancelTicket{Token: cmd.Token}, admin, 200)
	c.send(apply, cmd, admin, 403)
	if _, err := h.s.Me(firstSession); err != nil {
		t.Fatal("rejected reset revoked the first account", err)
	}

	cmd = issue()
	c.send(apply, cmd, admin, 200)
	c.send(apply, cmd, admin, 409)
	if _, err := h.s.Me(firstSession); !errors.Is(err, app.ErrSession) {
		t.Fatal("reset did not revoke the first account", err)
	}
	if _, err := h.s.Me(otherSession); err != nil {
		t.Fatal("reset affected the other account", err)
	}
	// Recovery preserves the member's own authenticator across the forced
	// password rotation. Its original seed still authorizes a fresh code.
	c.send("/api/v1/me", nil, original, 401)
	member.Password = in.Change.Temporary
	_, limited := c.send("/api/v1/login", member, "", 200)
	c.send("/api/v1/me/password/skip", api.Done{}, limited, 403)
	member.Password = testSecret + "-recovered"
	c.send("/api/v1/me/password", api.PasswordChange{Current: in.Change.Temporary, Next: member.Password}, limited, 200)
	_, rotated := c.send("/api/v1/login", member, "", 200)
	c.send("/api/v1/me/authenticator/disable", api.Proof{Password: member.Password, Code: code(memberSeed)}, rotated, 200)

	// A stale member revision also prevents replay. Verify independent
	// consumption of the ticket and the number of committed effects.
	var outstanding, consumed, resets int
	if err := h.db.Read().QueryRow(`SELECT (SELECT count(*) FROM iam_confirmations),
		count(*) FILTER (WHERE action='confirmation.consume'),
		count(*) FILTER (WHERE action='members.password.reset')
		FROM audit_records WHERE outcome='ok'`).Scan(&outstanding, &consumed, &resets); err != nil || outstanding != 0 || consumed != 1 || resets != 1 {
		t.Fatal("outstanding, consumed, resets", outstanding, consumed, resets, err)
	}
}

func TestMemberRecoveryRechecksPasswordAndAdministrator(t *testing.T) {
	h := rolesFixture(t)
	target, session := h.account(t, "target")
	editor, actor, _ := h.operator(t, "editor", "iam.members")
	admin := h.bind(t, editor, h.builtin(t, "space_admin"), domain.Whole)
	review := api.MemberPasswordReview{
		Change: api.MemberPassword{ID: target.ID, Revision: target.Revision, Temporary: testSecret + "-temporary"},
		Proof:  operatorProof(),
	}
	issue := func() api.MemberPasswordApply {
		t.Helper()
		ticket, err := h.s.ReviewMemberPassword(actor, review)
		if err != nil {
			t.Fatal(err)
		}
		return api.MemberPasswordApply{Change: review.Change, Token: ticket.Token}
	}

	cmd := issue()
	// A password change advances the target's epoch without changing the
	// member or space revision. A prior ticket cannot overwrite it.
	next := testSecret + "-personal"
	if err := h.s.ChangePassword(session, api.PasswordChange{Current: operatorProof().Password, Next: next}); err != nil {
		t.Fatal(err)
	}
	if err := h.s.ApplyMemberPassword(actor, cmd); !errors.Is(err, app.ErrConflict) {
		t.Fatal("ticket outlived the target's password", err)
	}

	cmd = issue()
	if err := h.s.Withdraw(h.admin, withdraw(admin)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.s.Members(actor); err != nil {
		t.Fatal("editor lost independent directory access", err)
	}
	if err := h.s.ApplyMemberPassword(actor, cmd); !errors.Is(err, app.ErrDenied) {
		t.Fatal("ticket outlived administrator authority", err)
	}
	if _, err := h.s.ReviewMemberPassword(actor, review); !errors.Is(err, app.ErrDenied) {
		t.Fatal("editor could obtain a new ticket", err)
	}
	mustLogin(t, h.s, "east", target.Handle, next)
}

func TestHTTPGrantPreviewRechecksAuthority(t *testing.T) {
	h := rolesFixture(t)
	issuer, _ := h.account(t, "issuer")
	target, _ := h.account(t, "recipient")
	authority := grant(issuer, h.create(t, "授权员", "iam.roles", "iam.bindings"), domain.Whole)
	authority.EndsAt = h.now.Add(time.Minute).UnixMilli()
	if _, err := h.s.Grant(h.admin, authority); err != nil {
		t.Fatal(err)
	}
	g := grant(target, h.create(t, "项目管理", "notes.manage"), scopeA)
	g.EndsAt = h.now.Add(3 * time.Minute).UnixMilli()
	c := h.server(t)
	_, session := c.send("/api/v1/login", api.Login{Space: "east", Handle: issuer.Handle, Password: operatorProof().Password}, "", 200)
	prepare := func() (api.Limit, api.ConfirmChange) {
		t.Helper()
		limit, err := h.s.Delegate(h.admin, api.Delegate{MemberID: issuer.ID, Permission: "notes.manage", Scope: scopeA, EndsAt: g.EndsAt})
		if err != nil {
			t.Fatal(err)
		}
		change := api.RoleChange{Revision: h.snapshot(t).Revision, Grant: &g}
		raw, _ := c.send("/api/v1/iam/changes/preview", change, session, 200)
		var impact api.ChangeImpact
		if err := json.Unmarshal(raw, &impact); err != nil || impact.Token == "" || impact.ExpiresAt <= authority.EndsAt {
			t.Fatal("expected preview to outlive binding", err)
		}
		return limit, api.ConfirmChange{Change: change, Token: impact.Token, ExpiresAt: impact.ExpiresAt}
	}
	limit, cmd := prepare()
	if err := h.s.WithdrawLimit(h.admin, api.Withdrawal{ID: limit.ID, Revision: limit.Revision}); err != nil {
		t.Fatal(err)
	}
	c.send("/api/v1/iam/changes/apply", cmd, session, 409)
	c.send("/api/v1/iam/bindings", g, session, 403)

	// Time alone changes effective permissions. The session, delegation,
	// space revision and preview are all still valid.
	_, cmd = prepare()
	h.now = h.now.Add(time.Minute)
	c.send("/api/v1/me", nil, session, 200)
	c.send("/api/v1/iam/changes/apply", cmd, session, 403)
	c.send("/api/v1/iam/bindings", g, session, 403)
	after := h.snapshot(t)
	if after.Revision != cmd.Change.Revision {
		t.Fatal("rejected grant changed space revision")
	}
	for _, b := range after.Bindings {
		if b.MemberID == target.ID {
			t.Fatal("rejected grant created a binding")
		}
	}
}

func TestMemberRecoveryChecksTargetBeforeProof(t *testing.T) {
	h := rolesFixture(t)
	target, session := h.account(t, "target")
	in := api.MemberPasswordReview{
		Change: api.MemberPassword{ID: target.ID, Revision: target.Revision + 1, Temporary: testSecret + "-temporary"},
		Proof:  api.Proof{Password: testSecret + "-wrong"},
	}
	// This command is stale regardless of the identity proof. Reject it
	// without treating the stale view as a failed account verification.
	if _, err := h.s.ReviewMemberPassword(h.admin, in); !errors.Is(err, app.ErrConflict) {
		t.Fatal("stale target should take precedence", err)
	}
	in.Change.Revision = target.Revision
	in.Change.Temporary = ""
	if _, err := h.s.ReviewMemberPassword(h.admin, in); !errors.Is(err, app.ErrInvalid) {
		t.Fatal("invalid temporary password", err)
	}
	in.Change.Temporary = testSecret + "-temporary"
	_, editor, _ := h.operator(t, "editor", "iam.members")
	if _, err := h.s.ReviewMemberPassword(editor, in); !errors.Is(err, app.ErrDenied) {
		t.Fatal("directory editor could review a reset", err)
	}
	var attempts int
	if err := h.db.Read().QueryRow("SELECT count(*) FROM sign_in_limits").Scan(&attempts); err != nil || attempts != 0 {
		t.Fatal("unexpected proof attempt", attempts, err)
	}
	if _, err := h.s.Me(session); err != nil {
		t.Fatal("target lost its session", err)
	}
}

func TestHTTPMemberRecoveryPreview(t *testing.T) {
	h := rolesFixture(t)
	target, session := h.account(t, "target")
	editor, actor, _ := h.operator(t, "editor", "iam.members")
	if _, err := h.s.CreateSpace(h.admin, api.CreateSpace{Slug: "west", Name: "西部"}); err != nil {
		t.Fatal(err)
	}
	c := h.server(t)
	c.secrets = append(c.secrets, testSecret)
	_, admin := c.send("/api/v1/login", api.Login{Space: "east", Handle: "admin", Password: testSecret}, "", 200)
	_, west := c.send("/api/v1/login", api.Login{Space: "west", Handle: "admin", Password: testSecret}, "", 200)
	const path = "/api/v1/iam/members/password/preview"
	in := api.MemberPasswordTarget{ID: target.ID, Revision: target.Revision}
	c.send(path, in, "", 401)
	c.send(path, in, west, 403)
	c.send(path, in, admin, 401, "X-Matrestra-Space", "stale")
	c.send(path, api.MemberPasswordTarget{ID: target.ID}, admin, 400)
	c.send(path, api.MemberPasswordTarget{Revision: target.Revision}, admin, 400)
	c.send(path, api.MemberPasswordTarget{ID: target.ID, Revision: target.Revision + 1}, admin, 409)
	c.send(path, api.MemberPasswordTarget{ID: editor.ID, Revision: editor.Revision}, admin, 403)
	// Preview must not accept either an operator proof or a temporary password.
	for _, key := range []string{"temporary", "proof", "token"} {
		c.send(path, map[string]any{"id": in.ID, "revision": in.Revision, key: "unused"}, admin, 400)
	}
	before := h.snapshot(t).Revision
	data, _ := c.send(path, in, admin, 200)
	var fields map[string]any
	if err := json.Unmarshal(data, &fields); err != nil || len(fields) != 1 || fields["ok"] != true {
		t.Fatal("preview should only return eligibility", err)
	}
	if got := h.snapshot(t).Revision; got != before {
		t.Fatal("preview changed space revision")
	}
	var tickets int
	if err := h.db.Read().QueryRow("SELECT count(*) FROM iam_confirmations").Scan(&tickets); err != nil || tickets != 0 {
		t.Fatal("preview issued a ticket", tickets, err)
	}
	if err := h.s.PreviewMemberPassword(actor, in); !errors.Is(err, app.ErrDenied) {
		t.Fatal("directory-only preview", err)
	}
	// Receipt of a valid preview cannot prevent a protected assignment from
	// taking effect before the administrator submits their proof.
	h.bind(t, target, h.builtin(t, "space_admin"), domain.Whole)
	c.send(path, in, admin, 403)
	cmd := api.MemberPassword{ID: in.ID, Revision: in.Revision, Temporary: testSecret + "-new"}
	c.send("/api/v1/iam/members/password/review", api.MemberPasswordReview{
		Change: cmd, Proof: api.Proof{Password: testSecret},
	}, admin, 403)
	if _, err := h.s.Me(session); err != nil {
		t.Fatal("preview revoked a session", err)
	}
}

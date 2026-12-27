//go:build flows || rooms || complete

package host

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/clients"
	clientapp "github.com/Yui100901/matrestra/internal/modules/clients/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestClientConsentAndCodeExchange(t *testing.T) {
	h, o := clientFlow(t)
	advance := h.wireClock()
	w := h.serveClient(t)
	v, _, _ := h.operator(t, "visitor", "projects.read", "scenes.read", "scenes.run")
	reader, _, _ := h.operator(t, "reader", "projects.read", "scenes.read", "scenes.run")
	app, other := h.tablet(t), h.tablet(t)
	g := *h.edit(t, clientGrant(app, h.scope(v, o))).Grant
	cookie, otherLogin := w.loginUser(t, v), w.loginUser(t, v)
	for k, bad := range map[string]string{"client_id": other.ID, "response_type": "token", "code_challenge_method": "plain", "code_challenge": "123", "state": "x", "scope": app.ID, "redirect_uri": app.Registration.RedirectURI + "/extra", "response_mode": "fragment"} {
		q, _ := authorization(app, g)
		q.Set(k, bad)
		r := w.send(t, w.request(t, "GET", "/open/v1/oauth/authorize?"+q.Encode(), ""))
		r.expect(t, 400, nil)
		if r.header.Get("Location") != "" {
			t.Fatal("unsafe callback", k)
		}
	}
	q, _ := authorization(app, g)
	request := w.begin(t, q)
	prompt := api.ClientPrompt{RequestID: request}
	decision := api.ClientDecision{RequestID: request, Allow: true}
	w.browser(t, cookie, "decision", decision).expect(t, 403, nil)
	w.browser(t, w.loginUser(t, reader), "consent", prompt).expect(t, 403, nil)
	w.browser(t, cookie, "consent", prompt).expect(t, 200, nil)
	w.browser(t, otherLogin, "decision", decision).expect(t, 403, nil)
	decision.Allow = false
	var denied api.ClientRedirect
	w.browser(t, cookie, "decision", decision).expect(t, 200, &denied)
	if strings.Contains(denied.Location, "code=") || !strings.Contains(denied.Location, "error=access_denied") || !strings.Contains(denied.Location, q.Get("state")) {
		t.Fatal("denied redirect")
	}
	form := w.authorize(t, cookie, app, g)
	good := form.Get("code_verifier")
	form.Set("code_verifier", rand.Text()+rand.Text())
	w.oauth(t, "token", form, "", "").expect(t, 400, nil)
	form.Set("code_verifier", good)
	w.oauth(t, "token", form, "", "").expect(t, 400, nil)
	form = w.authorize(t, cookie, app, g)
	form.Add("client_id", app.ID)
	w.oauth(t, "token", form, "", "").expect(t, 400, nil)
	form.Set("client_id", other.ID)
	w.oauth(t, "token", form, "", "").expect(t, 400, nil)
	form.Set("client_id", app.ID)
	form.Set("redirect_uri", app.Registration.RedirectURI+"-wrong")
	w.oauth(t, "token", form, "", "").expect(t, 400, nil)
	form.Set("redirect_uri", app.Registration.RedirectURI)
	w.oauth(t, "token", form, app.ID, "shared").expect(t, 400, nil)

	// The authoritative single-use claim is in SQLite, not a manager mutex.
	var wg sync.WaitGroup
	responses := make(chan reply, 4)
	for range cap(responses) {
		wg.Go(func() { responses <- w.oauth(t, "token", form, "", "") })
	}
	wg.Wait()
	close(responses)
	successes := 0
	var tok clientapp.Token
	for res := range responses {
		if res.status == 200 {
			successes++
			res.expect(t, 200, &tok)
			if bytes.Contains(res.body, []byte("refresh_token")) {
				t.Fatal("refresh token")
			}
		} else {
			res.expect(t, 400, nil)
		}
	}
	if successes != 1 {
		t.Fatal("code redemption count", successes)
	}
	who := w.bearer(t, tok.AccessToken, true)
	w.bearer(t, who.Client.SessionID, false)
	w.bearer(t, form.Get("code"), false)
	w.bearer(t, cookie, false)
	trace, err := h.bus.History(t.Context(), who.Client.Space, who.Client.SessionID)
	if err != nil || len(trace) != 1 || trace[0].Subject != v.ID || trace[0].Actor != app.ID || trace[0].Target != g.ID {
		t.Fatal("missing OAuth audit", err)
	}
	raw, _ := json.Marshal(trace)
	for _, bad := range []string{tok.AccessToken, form.Get("code"), form.Get("code_verifier"), cookie, request} {
		if bytes.Contains(raw, []byte(bad)) {
			t.Fatal("plaintext in audit")
		}
	}
	revoke := url.Values{"token": {tok.AccessToken}, "client_id": {other.ID}}
	w.oauth(t, "revoke", revoke, "", "").expect(t, 200, nil)
	w.bearer(t, tok.AccessToken, true)
	revoke.Set("client_id", app.ID)
	w.oauth(t, "revoke", revoke, "", "").expect(t, 200, nil)
	w.oauth(t, "revoke", revoke, "", "").expect(t, 200, nil)
	w.bearer(t, tok.AccessToken, false)
	token := w.exchange(t, cookie, app, g)
	form = w.authorize(t, cookie, app, g)
	prompt.RequestID = w.begin(t, q)
	advance(time.Minute)
	w.oauth(t, "token", form, "", "").expect(t, 400, nil)
	advance(4 * time.Minute)
	w.browser(t, cookie, "consent", prompt).expect(t, 403, nil)
	w.bearer(t, token, true)
	advance(10 * time.Minute)
	w.bearer(t, token, false)
}

func TestClientMachineExchangeAndRotation(t *testing.T) {
	h, o := clientFlow(t)
	h.wireClock()
	w := h.serveClient(t)
	m, binding := h.machine(t)
	wall := h.edit(t, registerClient(api.ClientRegistration{Kind: "machine", Name: "Wall", MachineID: m.ID})).Application
	first := h.edit(t, appChange(wall, "rotate"))
	wall = h.edit(t, appChange(first.Application, "enable")).Application
	g := *h.edit(t, clientGrant(wall, h.scope(m, o))).Grant
	form := url.Values{"grant_type": {"client_credentials"}, "scope": {g.ID}}
	w.oauth(t, "token", form, "", "").expect(t, 401, nil)
	w.oauth(t, "token", form, wall.ID, "wrong").expect(t, 401, nil)
	w.oauth(t, "token", form, h.tablet(t).ID, first.Secret).expect(t, 401, nil)
	w.oauth(t, "token", url.Values{"grant_type": {"client_credentials"}, "scope": {rand.Text()}}, wall.ID, first.Secret).expect(t, 400, nil)
	w.bearer(t, first.Secret, false)
	var token clientapp.Token
	w.oauth(t, "token", form, wall.ID, first.Secret).expect(t, 200, &token)
	who := w.bearer(t, token.AccessToken, true)
	if who.Client.Subject != m.ID || who.Client.AppID != wall.ID {
		t.Fatal("machine identity")
	}
	// Neither an access token nor a client key is an administrative session.
	for _, value := range []string{first.Secret, token.AccessToken} {
		w.browser(t, value, "list", api.ClientQuery{}).expect(t, 401, nil)
		r := w.request(t, "GET", "/api/v1/me", "")
		r.Header.Set("Authorization", "Bearer "+value)
		w.send(t, r).expect(t, 401, nil)
	}
	if _, err := h.s.Login(t.Context(), api.Login{Space: "east", Handle: m.Handle, Password: first.Secret}); err == nil {
		t.Fatal("machine logged in as person")
	}
	v, _ := h.previewClient(t, appChange(wall, "rotate"))
	if v.AffectedSessions != 1 || v.AffectedGrants != 0 {
		t.Fatal("key rotation impact")
	}
	next := h.edit(t, appChange(wall, "rotate"))
	w.bearer(t, token.AccessToken, false)
	w.oauth(t, "token", form, wall.ID, first.Secret).expect(t, 401, nil)
	w.oauth(t, "token", form, wall.ID, next.Secret).expect(t, 200, &token)
	w.bearer(t, token.AccessToken, true)
	if err := h.s.Withdraw(h.admin, withdraw(binding)); err != nil {
		t.Fatal(err)
	}
	w.bearer(t, token.AccessToken, false)
	w.oauth(t, "token", form, wall.ID, next.Secret).expect(t, 400, nil)
}

func TestClientOldSessionsMustRemainDead(t *testing.T) {
	h, o := clientFlow(t)
	h.wireClock()
	w := h.serveClient(t)
	user, _, _ := h.operator(t, "panel", "projects.read", "scenes.read", "scenes.run")
	cookie := w.loginUser(t, user)
	a, b := h.tablet(t), h.tablet(t)
	g := h.scope(user, o)
	one := *h.edit(t, clientGrant(a, g)).Grant
	two := *h.edit(t, clientGrant(b, g)).Grant
	ta, tb := w.exchange(t, cookie, a, one), w.exchange(t, cookie, b, two)
	code := w.authorize(t, cookie, a, one)
	c := appChange(a, "revoke")
	c.GrantID = one.ID
	q, _ := authorization(a, one)
	prompt := api.ClientPrompt{RequestID: w.begin(t, q)}
	impact, old := h.previewClient(t, c)
	if impact.AffectedSessions != 1 || impact.AffectedGrants != 1 || impact.AffectedCodes != 1 || impact.AffectedConsents != 1 ||
		len(impact.AffectedGrantIDs) != 1 || impact.AffectedGrantIDs[0] != one.ID || impact.SessionRevision == "" {
		t.Fatal("scope impact")
	}
	// Replace the only live token. The counts in the dialog stay identical.
	w.oauth(t, "revoke", url.Values{"token": {ta}, "client_id": {a.ID}}, "", "").expect(t, 200, nil)
	ta = w.exchange(t, cookie, a, one)
	recheck, err := h.registry.Preview(h.ctx, c)
	if err != nil || recheck.AffectedSessions != 1 || recheck.SessionRevision == impact.SessionRevision {
		t.Fatal("stale session set", err)
	}
	if _, err := h.registry.Apply(h.ctx, old); !errors.Is(err, access.ErrConflict) {
		t.Fatal("approved a different session set", err)
	}
	w.bearer(t, ta, true)
	h.edit(t, c)
	w.browser(t, cookie, "consent", prompt).expect(t, 403, nil)
	w.bearer(t, ta, false)
	w.oauth(t, "token", code, "", "").expect(t, 400, nil)
	w.bearer(t, tb, true)
	fresh := *h.edit(t, clientGrant(a, g)).Grant
	current := w.exchange(t, cookie, a, fresh)
	w.bearer(t, ta, false)
	stopped := h.edit(t, appChange(a, "disable")).Application
	h.edit(t, appChange(stopped, "enable"))
	w.bearer(t, current, false)
	w.bearer(t, tb, true)
	for i, enabled := range []bool{false, true} {
		if err := h.s.UpdateMember(h.admin, api.UpdateMember{ID: user.ID, Revision: user.Revision + int64(i), Enabled: enabled}); err != nil {
			t.Fatal(err)
		}
		w.bearer(t, tb, false)
	}
}

func TestClientRestoreAndGrantDeadline(t *testing.T) {
	h, o := clientFlow(t)
	advance := h.wireClock()
	w := h.serveClient(t)
	user, _, _ := h.operator(t, "panel", "projects.read", "scenes.read", "scenes.run")
	cookie := w.loginUser(t, user)
	a := h.tablet(t)
	g := h.scope(user, o)
	g.ExpiresAt = h.now.Add(25 * time.Second).UnixMilli()
	one := *h.edit(t, clientGrant(a, g)).Grant
	var tok clientapp.Token
	w.oauth(t, "token", w.authorize(t, cookie, a, one), "", "").expect(t, 200, &tok)
	if tok.ExpiresIn != 25 {
		t.Fatal("session outlived scope", tok.ExpiresIn)
	}
	advance(25 * time.Second)
	w.bearer(t, tok.AccessToken, false)
	next := *h.edit(t, clientGrant(a, h.scope(user, o))).Grant
	current := w.exchange(t, cookie, a, next)
	pending := w.authorize(t, cookie, a, next)
	machine, _ := h.machine(t)
	wall := h.edit(t, registerClient(api.ClientRegistration{Name: "Restored", Kind: "machine", MachineID: machine.ID})).Application
	wall = h.edit(t, appChange(wall, "rotate")).Application
	wall = h.edit(t, appChange(wall, "enable")).Application
	if err := h.db.Write(t.Context(), clients.Bundle.BeforeResume); err != nil {
		t.Fatal(err)
	}
	w.bearer(t, current, false)
	w.oauth(t, "token", pending, "", "").expect(t, 401, nil)
	h.state(t, next, "revoked")
	list, err := h.registry.List(h.ctx, api.ClientQuery{})
	if err != nil || len(list.Apps) != 2 {
		t.Fatal("restored inventory", err)
	}
	for _, app := range list.Apps {
		if app.Enabled || app.HasKey {
			t.Fatal("restored live client")
		}
		if app.ID == wall.ID {
			h.reject(t, appChange(app, "enable"))
		}
	}
}

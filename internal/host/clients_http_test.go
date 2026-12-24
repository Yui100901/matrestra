//go:build iot || rooms || flows || complete

package host

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	clients "github.com/Yui100901/matrestra/internal/modules/clients/app"
	clientshttp "github.com/Yui100901/matrestra/internal/modules/clients/http"
	iamhttp "github.com/Yui100901/matrestra/internal/modules/iam/http"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
	"github.com/go-chi/chi/v5"
)

type clientWeb struct {
	*clientLab
	url  string
	http *http.Client
}

func (h *clientLab) serveClient(t *testing.T) *clientWeb {
	t.Helper()
	router := chi.NewRouter()
	router.Use(httpx.Secure)
	iamhttp.Mount(t.Context(), router.With(iamhttp.Protect(h.s)), h.s)
	clientshttp.Mount(router.With(iamhttp.Protect(h.s)), h.registry)
	clientshttp.Open(t.Context(), router, h.registry)
	srv := httptest.NewTLSServer(router)
	t.Cleanup(srv.Close)
	cli := srv.Client()
	cli.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &clientWeb{clientLab: h, url: srv.URL, http: cli}
}

func (h *clientWeb) loginUser(t *testing.T, user api.Member) string {
	t.Helper()
	key, err := h.s.Login(t.Context(), api.Login{Space: "east", Handle: user.Handle, Password: testSecret + "-rotated"})
	if err != nil {
		t.Fatal(err)
	}
	return key
}

type reply struct {
	status int
	header http.Header
	body   []byte
}

func (h *clientWeb) send(t *testing.T, r *http.Request) reply {
	t.Helper()
	resp, err := h.http.Do(r)
	if err != nil {
		t.Fatal("controller transport failed")
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil || resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatal("controller response", err)
	}
	return reply{status: resp.StatusCode, header: resp.Header, body: data}
}

func (r reply) expect(t *testing.T, want int, dst any) {
	t.Helper()
	if r.status != want {
		t.Fatalf("controller status %d, expected %d", r.status, want)
	}
	if dst != nil && json.Unmarshal(r.body, dst) != nil {
		t.Fatal("invalid controller JSON")
	}
}

func (h *clientWeb) request(t *testing.T, method, path, body string) *http.Request {
	t.Helper()
	r, err := http.NewRequestWithContext(t.Context(), method, h.url+path, strings.NewReader(body))
	if err != nil {
		t.Fatal("request")
	}
	return r
}

func (h *clientWeb) browser(t *testing.T, cookie, kind string, in any) reply {
	t.Helper()
	data, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	r := h.request(t, "POST", "/api/v1/clients/"+kind, string(data))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", h.url)
	r.AddCookie(&http.Cookie{Name: iamhttp.CookieName, Value: cookie})
	return h.send(t, r)
}

func (h *clientWeb) oauth(t *testing.T, route string, q url.Values, id, secret string) reply {
	t.Helper()
	r := h.request(t, "POST", "/open/v1/oauth/"+route, q.Encode())
	if id != "" {
		r.SetBasicAuth(id, secret)
	}
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return h.send(t, r)
}

func authorization(app api.ClientApp, g api.ClientGrant) (url.Values, string) {
	verifier := rand.Text() + rand.Text()
	hash := sha256.Sum256([]byte(verifier))
	return url.Values{
		"client_id": {app.ID}, "redirect_uri": {app.Registration.RedirectURI}, "scope": {g.ID}, "response_type": {"code"}, "state": {rand.Text()},
		"code_challenge_method": {"S256"}, "code_challenge": {base64.RawURLEncoding.EncodeToString(hash[:])},
	}, verifier
}

func (h *clientWeb) begin(t *testing.T, q url.Values) string {
	t.Helper()
	res := h.send(t, h.request(t, "GET", "/open/v1/oauth/authorize?"+q.Encode(), ""))
	res.expect(t, 303, nil)
	u, err := url.Parse(res.header.Get("Location"))
	if err != nil || u.IsAbs() || u.Host != "" || u.Path != "/console/authorize" || len(u.Query()) != 1 || u.Query().Get("request") == "" {
		t.Fatal("unsafe prompt redirect")
	}
	return u.Query().Get("request")
}

func (h *clientWeb) authorize(t *testing.T, user string, app api.ClientApp, g api.ClientGrant) url.Values {
	t.Helper()
	q, verifier := authorization(app, g)
	id := h.begin(t, q)
	var prompt api.ClientConsent
	h.browser(t, user, "consent", api.ClientPrompt{RequestID: id}).expect(t, 200, &prompt)
	if prompt.AppID != app.ID || prompt.Scope.InstanceID != g.Scope.InstanceID || prompt.GrantID != g.ID {
		t.Fatal("consent mismatch")
	}
	var redirect api.ClientRedirect
	decision := api.ClientDecision{RequestID: id, Allow: true}
	h.browser(t, user, "decision", decision).expect(t, 200, &redirect)
	u, err := url.Parse(redirect.Location)
	if err != nil || u.Query().Get("state") != q.Get("state") || u.Query().Get("code") == "" || strings.Split(redirect.Location, "?")[0] != app.Registration.RedirectURI {
		t.Fatal("callback")
	}
	h.browser(t, user, "decision", decision).expect(t, 403, nil)
	return url.Values{"client_id": {app.ID}, "redirect_uri": {app.Registration.RedirectURI}, "code": {u.Query().Get("code")}, "code_verifier": {verifier}, "grant_type": {"authorization_code"}}
}

func (h *clientWeb) bearer(t *testing.T, raw string, active bool) clients.Access {
	t.Helper()
	var a clients.Access
	err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		var err error
		a, err = h.registry.Access(ctx, tx, raw)
		return err
	})
	if (err == nil) != active {
		t.Fatal("control session", active, err)
	}
	return a
}

func (h *clientWeb) exchange(t *testing.T, cookie string, app api.ClientApp, g api.ClientGrant) string {
	t.Helper()
	q := h.authorize(t, cookie, app, g)
	var tok clients.Token
	h.oauth(t, "token", q, "", "").expect(t, 200, &tok)
	if tok.ExpiresIn > 900 || tok.ExpiresIn <= 0 || tok.Scope != g.ID || tok.TokenType != "Bearer" {
		t.Fatal("invalid token scope")
	}
	a := h.bearer(t, tok.AccessToken, true)
	if a.Client.Subject != g.Scope.MemberID || a.Client.AppID != app.ID || a.Client.GrantID != g.ID || a.Client.SessionID == tok.AccessToken {
		t.Fatal("mismatched caller")
	}
	return tok.AccessToken
}

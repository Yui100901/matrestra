package host

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam"
	iamhttp "github.com/Yui100901/matrestra/internal/modules/iam/http"
	"github.com/Yui100901/matrestra/internal/modules/notes"
	"github.com/Yui100901/matrestra/internal/platform"
	"github.com/Yui100901/matrestra/internal/platform/lifecycle"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

type client struct {
	t       *testing.T
	server  *httptest.Server
	secrets []string
}

func (c *client) send(path string, in any, token string, want int, headers ...string) ([]byte, string) {
	c.t.Helper()
	method := "GET"
	var buf bytes.Buffer
	if in != nil {
		method = "POST"
		if err := json.NewEncoder(&buf).Encode(in); err != nil {
			c.t.Fatal(err)
		}
	}
	req, err := http.NewRequestWithContext(c.t.Context(), method, c.server.URL+path, &buf)
	if err != nil {
		c.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.AddCookie(&http.Cookie{Name: iamhttp.CookieName, Value: token})
	}
	for i := 0; i < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := c.server.Client().Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != want || res.Header.Get("Cache-Control") != "no-store" {
		c.t.Fatalf("%s status=%d want=%d read=%v", path, res.StatusCode, want, err)
	}
	var session string
	for _, cookie := range res.Cookies() {
		if cookie.Name != iamhttp.CookieName || !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || !cookie.Secure || cookie.Path != "/api/v1" {
			c.t.Fatal("insecure session cookie")
		}
		session = cookie.Value
		if session != "" {
			c.secrets = append(c.secrets, session)
		}
	}
	for _, secret := range c.secrets {
		if bytes.Contains(data, []byte(secret)) {
			c.t.Fatal("secret in response")
		}
	}
	return data, session
}

func TestHTTPAccountSecurity(t *testing.T) {
	ctx := t.Context()
	h := newLab(t, notes.Bundle)
	s := newAccounts(t, h)
	manager, err := lifecycle.New(ctx, h.bus, []module.Bundle{platform.Bundle, iam.Bundle, notes.Bundle}, s.Authorize)
	if err != nil {
		t.Fatal(err)
	}
	r := router(func() bool { return true })
	mountIdentity(ctx, r, s, manager, nil)
	server := httptest.NewTLSServer(r)
	defer server.Close()
	code, err := s.IssueCode(ctx)
	if err != nil {
		t.Fatal(err)
	}
	c := client{t, server, []string{testSecret, code}}
	c.send("/api/v1/setup", nil, "", 200)
	in := fixtureInput(code)
	c.send("/api/v1/setup", in, "", 403, "Origin", "https://outside.invalid")
	c.send("/api/v1/setup", in, "", 200)
	c.send("/api/v1/setup", in, "", 404)
	c.send("/api/admin/users", nil, "", 404)
	c.send("/api/v1/me", nil, "", 401, "Authorization", "Bearer "+code)
	c.send("/api/v1/login", api.Login{Space: "east", Handle: "admin", Password: "incorrect"}, "", 401)
	_, token := c.send("/api/v1/login", api.Login{Space: "east", Handle: "admin", Password: testSecret}, "", 200)
	if token == "" {
		t.Fatal("no session")
	}
	c.send("/api/v1/iam/members", nil, token, 200)
	c.send("/api/v1/me", nil, token, 401, "X-Matrestra-Space", "stale")
	c.send("/api/v1/logout", api.Done{}, token, 403, "Sec-Fetch-Site", "cross-site")
	c.send("/api/v1/modules", nil, token, 200)
	c.send("/api/v1/modules", nil, "", 403)

	var plan lifecycle.Impact
	raw, _ := c.send("/api/v1/modules/notes/preview", map[string]bool{"enable": true}, token, 200)
	if err := json.Unmarshal(raw, &plan); err != nil || plan.Token == "" {
		t.Fatal("plan")
	}
	c.send("/api/v1/iam/members", api.AddMember{Handle: "node1", Kind: "device", DisplayName: "探头"}, token, 200)
	c.send("/api/v1/modules/apply", map[string]string{"token": plan.Token}, token, 409)
	raw, _ = c.send("/api/v1/modules/notes/preview", map[string]bool{"enable": true}, token, 200)
	if err := json.Unmarshal(raw, &plan); err != nil || plan.Token == "" {
		t.Fatal("plan")
	}
	c.send("/api/v1/modules/apply", map[string]string{"token": plan.Token}, token, 200)
	c.send("/api/v1/modules/notes/page", nil, token, 403)
	c.send("/api/v1/modules/notes/operations", api.Done{}, token, 403)
	c.send("/api/v1/modules/entries", nil, token, 200)
	streamCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(streamCtx, "GET", server.URL+"/api/v1/me/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(&http.Cookie{Name: iamhttp.CookieName, Value: token})
	res, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	lines := bufio.NewReader(res.Body)
	if line, err := lines.ReadString('\n'); err != nil || line != "event: ready\n" {
		t.Fatal("no ready event", err)
	}
	c.send("/api/v1/logout", api.Done{}, token, 200)
	rest, err := io.ReadAll(lines)
	if err != nil || !strings.Contains(string(rest), "event: revoked") || bytes.Contains(rest, []byte(token)) {
		t.Fatal("stream survived revocation", err)
	}
	c.send("/api/v1/me", nil, token, 401)
}

func TestHTTPModuleSessionEvents(t *testing.T) {
	h := rolesFixture(t)
	_, writer, _ := h.operator(t, "writer", "notes.read", "notes.write")
	op, err := h.Start(writer, "notes")
	if err != nil {
		t.Fatal(err)
	}
	r := router(func() bool { return true })
	mountIdentity(t.Context(), r, h.s, h.Manager, nil)
	server := httptest.NewTLSServer(r)
	defer server.Close()
	c := client{t, server, nil}
	_, token := c.send("/api/v1/login", api.Login{Space: "east", Handle: "writer", Password: testSecret + "-rotated"}, "", 200)
	c.send("/api/v1/modules", nil, token, 403)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", server.URL+"/api/v1/me/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(&http.Cookie{Name: iamhttp.CookieName, Value: token})
	res, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	lines := bufio.NewReader(res.Body)
	expect := func(event string, enabled bool) {
		t.Helper()
		for _, want := range []string{"event: " + event + "\n", "data: {}\n", "\n"} {
			if got, err := lines.ReadString('\n'); err != nil || got != want {
				t.Fatal("invalid or missing session event", event, err)
			}
		}
		raw, _ := c.send("/api/v1/me", nil, token, 200)
		var account api.Account
		if json.Unmarshal(raw, &account) != nil || slices.Contains(account.Permissions, "notes.read") != enabled {
			t.Fatal("permissions did not follow module state")
		}
	}
	expect("ready", true)
	h.toggle(t, false)
	expect("modules", false) // draining, receipt only
	c.send("/api/v1/modules/notes/page", nil, token, 404)
	if err := h.Receipt(writer, "notes", op); err != nil {
		t.Fatal(err)
	}
	expect("modules", false) // disabled, same effective permissions
	h.toggle(t, true)
	expect("modules", true)
	c.send("/api/v1/modules/notes/page", nil, token, 200)
}

func TestIdentityTransport(t *testing.T) {
	h := newLab(t)
	s := newAccounts(t, h)
	handler := iamhttp.Protect(s)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("insecure transport was accepted") }))
	r := httptest.NewRequest("POST", "http://example.test/api/v1/login", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
}

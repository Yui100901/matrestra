//go:build flows || rooms || complete

package host

import (
	"errors"
	"net/url"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/sdk/control"
)

func TestClientPublicSDKWithBothGrantTypes(t *testing.T) {
	h, op := clientFlow(t)
	h.wireClock()
	w := h.serveClient(t)
	user, _, _ := h.operator(t, "operator", "projects.read", "scenes.read", "scenes.run")
	cookie := w.loginUser(t, user)
	app := h.tablet(t)
	g := h.edit(t, clientGrant(app, h.scope(user, op))).Grant
	cfg := control.Config{Origin: w.url, AppID: app.ID, GrantID: g.ID, Transport: w.http.Transport}
	login, err := cfg.Begin(app.Registration.RedirectURI)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(login.URL())
	if err != nil || u.Path != "/open/v1/oauth/authorize" {
		t.Fatal("authorization URL")
	}
	id := w.begin(t, u.Query())
	w.browser(t, cookie, "consent", api.ClientPrompt{RequestID: id}).expect(t, 200, nil)
	var redirect api.ClientRedirect
	w.browser(t, cookie, "decision", api.ClientDecision{RequestID: id, Allow: true}).expect(t, 200, &redirect)
	session, err := login.Complete(t.Context(), redirect.Location)
	if err != nil {
		t.Fatal("public exchange", err)
	}
	if err := session.Revoke(t.Context(), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := login.Complete(t.Context(), redirect.Location); !errors.Is(err, control.ErrCallback) {
		t.Fatal("second callback", err)
	}
	m, _ := h.machine(t)
	wall := h.edit(t, registerClient(api.ClientRegistration{Name: "Kiosk", Kind: "machine", MachineID: m.ID})).Application
	key := h.edit(t, appChange(wall, "rotate"))
	wall = h.edit(t, appChange(key.Application, "enable")).Application
	g = h.edit(t, clientGrant(wall, h.scope(m, op))).Grant
	cfg.AppID, cfg.GrantID = wall.ID, g.ID
	service, err := cfg.Machine(t.Context(), key.Secret)
	if err != nil {
		t.Fatal("machine exchange", err)
	}
	if err := service.Revoke(t.Context(), key.Secret); err != nil {
		t.Fatal(err)
	}
	impact, err := h.registry.Preview(h.ctx, appChange(wall, "disable"))
	if err != nil || impact.AffectedSessions != 0 {
		t.Fatal("session not revoked")
	}
}

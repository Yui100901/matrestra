//go:build flows || rooms || complete

package host

import (
	"context"
	"database/sql"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/clients"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func TestSpaceLifecycleClientMustAuthorizeAgain(t *testing.T) {
	h, o := clientFlow(t)
	h.wireClock()
	w := h.serveClient(t)
	user, _, _ := h.operator(t, "panel", "projects.read", "scenes.read", "scenes.run")
	cookie := w.loginUser(t, user)
	app := h.tablet(t)
	grant := *h.edit(t, clientGrant(app, h.scope(user, o))).Grant
	token := w.exchange(t, cookie, app, grant)
	actor := w.bearer(t, token, true).Client
	code := w.authorize(t, cookie, app, grant)
	q, _ := authorization(app, grant)
	prompt := api.ClientPrompt{RequestID: w.begin(t, q)}
	// Exercise the client hook with an existing application and its real HTTP credentials.
	if err := h.bus.DB.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		now := h.bus.Now().UnixMilli()
		impact, err := clients.Bundle.Space.Inspect(ctx, tx, actor.Space, now)
		if err != nil || impact.Approvals != 1 {
			t.Fatalf("consent %+v %v", impact, err)
		}
		if err := clients.Bundle.Space.Pause(ctx, tx, actor.Space, now); err != nil {
			return err
		}
		return h.bus.SetSpaceState(ctx, tx, actor.Space, work.SpaceDraining)
	}); err != nil {
		t.Fatal(err)
	}
	w.bearer(t, token, false)
	w.send(t, w.request(t, "GET", "/open/v1/oauth/authorize?"+q.Encode(), "")).expect(t, 400, nil)
	if err := h.bus.DB.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		return h.bus.SetSpaceState(ctx, tx, actor.Space, work.SpaceActive)
	}); err != nil {
		t.Fatal(err)
	}
	w.bearer(t, token, false)
	w.oauth(t, "token", code, "", "").expect(t, 400, nil)
	w.browser(t, cookie, "consent", prompt).expect(t, 403, nil)
	w.bearer(t, w.exchange(t, cookie, app, grant), true)
}

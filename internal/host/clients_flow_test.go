//go:build flows || rooms || complete

package host

import (
	"errors"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func clientFlow(t *testing.T) (*clientLab, api.SceneOperation) {
	t.Helper()
	room, op := pureFlow(t, clientRights()...)
	op.Source = "APP"
	return withClients(room), room.publish(t, op)
}

func TestClientDirectoryShowsGrantRecordsWithoutAssumingLiveAccess(t *testing.T) {
	h, op := clientFlow(t)
	reader, ctx, _ := h.operator(t, "summary", "clients.read", "projects.read", "scenes.read", "scenes.run")
	app, other := h.tablet(t), h.tablet(t)
	check := func(v api.ClientApp, count, unrevoked int64) {
		t.Helper()
		for _, q := range []api.ClientQuery{{AppID: v.ID}, {Keyword: " " + v.ID + " "}} {
			page, err := h.registry.List(ctx, q)
			if err != nil || len(page.Apps) != 1 || page.Apps[0].ID != v.ID || page.Apps[0].GrantCount != count || page.Apps[0].Unrevoked != unrevoked {
				t.Fatalf("unexpected summary for %s, got %+v, %v", v.ID, page, err)
			}
		}
	}
	check(app, 0, 0)
	grant := *h.edit(t, clientGrant(app, h.scope(reader, op))).Grant
	check(app, 1, 1)
	check(other, 0, 0)
	revoke := appChange(app, "revoke")
	revoke.GrantID = grant.ID
	h.edit(t, revoke)
	check(app, 1, 0)
	check(other, 0, 0)
	if page, err := h.registry.List(ctx, api.ClientQuery{Keyword: "%"}); err != nil || len(page.Apps) > 0 {
		t.Fatal("literal keyword", err)
	}
	if _, err := h.registry.List(ctx, api.ClientQuery{AppID: app.ID, Keyword: other.ID}); err == nil {
		t.Fatal("ambiguous lookup")
	}
	if _, err := h.registry.Grants(ctx, api.ClientQuery{AppID: app.ID, Keyword: other.ID}); err == nil {
		t.Fatal("unexpected grant filter")
	}
}

func TestClientGrantApplicationSubjectAndLifetime(t *testing.T) {
	h, o := clientFlow(t)
	user, _, binding := h.operator(t, "visitor", "projects.read", "scenes.read", "scenes.run")
	reader, _, _ := h.operator(t, "reader", "projects.read", "scenes.read")
	apple := h.tablet(t)
	other := h.tablet(t)
	g := h.scope(user, o)
	g.Operations[0].Outputs = []string{"positive"}
	h.reject(t, clientGrant(apple, h.scope(reader, o)))
	for _, edit := range []func(*api.ClientScope){
		func(c *api.ClientScope) { c.MemberID = h.owner.ID },
		func(c *api.ClientScope) { c.ProjectID = "foreign" },
		func(c *api.ClientScope) { c.InstanceID = "other" },
		func(c *api.ClientScope) { c.BindingRevision++ },
		func(c *api.ClientScope) { c.Operations = nil },
		func(c *api.ClientScope) { c.Operations[0].Version++ },
		func(c *api.ClientScope) { c.Operations[0].Inputs = nil },
		func(c *api.ClientScope) { c.Operations[0].Outputs = []string{"extra"} },
		func(c *api.ClientScope) { c.Properties = []api.ClientField{{Role: "lamp", Field: "property.level"}} },
		func(c *api.ClientScope) { c.ExpiresAt = h.now.UnixMilli() },
		func(c *api.ClientScope) { c.Quota = 0 },
		func(c *api.ClientScope) { c.RatePerMinute = 0 },
		func(c *api.ClientScope) { c.TimeoutSeconds = 0 },
	} {
		bad := h.scope(user, o)
		edit(&bad)
		h.reject(t, clientGrant(apple, bad))
	}
	grant := clientGrant(apple, g)
	_, stop := h.previewClient(t, appChange(apple, "disable"))
	if ticket, err := h.registry.Review(h.ctx, api.ClientReview{Change: grant}); err == nil || ticket.Token != "" {
		t.Fatal("grant without identity proof")
	}
	for _, token := range []string{"", stop.Token} {
		if _, err := h.registry.Apply(h.ctx, api.ClientApply{Change: grant, Token: token}); err == nil {
			t.Fatal("granted scope with an impact ticket")
		}
	}
	_, ticket := h.previewClient(t, grant)
	ticket.Change.AppID = other.ID
	if _, err := h.registry.Apply(h.ctx, ticket); err == nil {
		t.Fatal("ticket transferred")
	}
	a := *h.edit(t, clientGrant(apple, g)).Grant
	if _, err := h.registry.Apply(h.ctx, stop); err == nil {
		t.Fatal("disabled despite a new, unreviewed grant")
	}
	h.state(t, a, "active")
	h.reject(t, clientGrant(apple, g))
	c := appChange(other, "revoke")
	c.GrantID = a.ID
	h.reject(t, c)
	c.AppID = apple.ID
	v, _ := h.previewClient(t, c)
	if v.AffectedGrants != 1 || v.Grant.ID != a.ID {
		t.Fatal("revocation", v)
	}
	h.edit(t, c)
	h.state(t, a, "revoked")
	g.StartsAt = h.now.Add(time.Minute).UnixMilli()
	b := *h.edit(t, clientGrant(apple, g)).Grant
	h.state(t, b, "scheduled")
	h.now = h.now.Add(time.Minute)
	h.state(t, b, "active")
	_, stale := h.previewClient(t, clientGrant(other, g))
	if err := h.s.Withdraw(h.admin, withdraw(binding)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.registry.Apply(h.ctx, stale); err == nil {
		t.Fatal("ticket survived recipient revocation")
	}
	h.state(t, b, "blocked")
	h.now = h.now.Add(time.Hour)
	h.state(t, b, "expired")
}

func TestClientMachineAndPublicGrantsAreDisjoint(t *testing.T) {
	h, o := clientFlow(t)
	m, _ := h.machine(t)
	visitor, _, _ := h.operator(t, "visitor", "projects.read", "scenes.read", "scenes.run")
	p := api.ClientRegistration{Name: "Wall", Kind: "machine", MachineID: m.ID}
	app := h.edit(t, registerClient(p)).Application
	app = h.edit(t, appChange(app, "rotate")).Application
	scope := h.scope(m, o)
	h.reject(t, clientGrant(app, scope))
	app = h.edit(t, appChange(app, "enable")).Application
	tablet := h.tablet(t)
	h.reject(t, clientGrant(tablet, scope))
	h.reject(t, clientGrant(app, h.scope(visitor, o)))
	first := *h.edit(t, clientGrant(app, scope)).Grant
	second := *h.edit(t, clientGrant(tablet, h.scope(visitor, o))).Grant
	h.state(t, first, "active")
	h.state(t, second, "active")
	v, disable := h.previewClient(t, appChange(app, "disable"))
	if v.AffectedGrants != 1 {
		t.Fatal(v)
	}
	app = h.edit(t, appChange(app, "rotate")).Application
	if _, err := h.registry.Apply(h.ctx, disable); err == nil {
		t.Fatal("stale impact")
	}
	h.state(t, first, "active")
	h.edit(t, appChange(app, "disable"))
	h.state(t, first, "revoked")
	h.state(t, second, "active")
	h.activate(t, "clients", false)
	if _, err := h.registry.List(h.ctx, api.ClientQuery{}); err == nil {
		t.Fatal("disabled module")
	}
	h.activate(t, "clients", true)
	h.state(t, second, "blocked")
}

func TestClientMFAOnlyForKeysAndGrants(t *testing.T) {
	h, op := clientFlow(t)
	m, _ := h.machine(t)
	if err := h.s.ConfigureAuthenticator(h.keyFor(t, app.AuthenticatorKey)); err != nil {
		t.Fatal(err)
	}
	factor, err := h.s.BeginAuthenticator(h.ctx, operatorProof())
	if err != nil {
		t.Fatal(err)
	}
	code := func() string {
		t.Helper()
		value, err := totp.GenerateCode(factor.Secret, h.now)
		if err != nil {
			t.Fatal("code generation")
		}
		return value
	}
	if err := h.s.EnableAuthenticator(h.ctx, api.ActivateAuthenticator{Code: code()}); err != nil {
		t.Fatal(err)
	}
	verified := func(change api.ClientChange) api.ClientResult {
		t.Helper()
		review := api.ClientReview{Change: change, Proof: operatorProof()}
		if ticket, err := h.registry.Review(h.ctx, review); !errors.Is(err, access.ErrDenied) || ticket.Token != "" {
			t.Fatal("missing second factor", change.Action, err)
		}
		h.now = h.now.Add(30 * time.Second)
		review.Proof.Code = code()
		ticket, err := h.registry.Review(h.ctx, review)
		if err != nil {
			t.Fatal("identity verification", change.Action, err)
		}
		if again, err := h.registry.Review(h.ctx, review); !errors.Is(err, access.ErrDenied) || again.Token != "" {
			t.Fatal("reused code", change.Action, err)
		}
		result, err := h.registry.Apply(h.ctx, api.ClientApply{Change: change, Token: ticket.Token})
		if err != nil {
			t.Fatal("verified operation", change.Action, err)
		}
		return result
	}
	reg := api.ClientRegistration{Kind: "machine", Name: "受托终端", MachineID: m.ID}
	out, err := h.registry.Apply(h.ctx, api.ClientApply{Change: registerClient(reg)})
	if err != nil || out.Application.HasKey || out.Application.Enabled || out.Secret != "" {
		t.Fatal("direct registration", err)
	}
	key := verified(appChange(out.Application, "rotate"))
	if key.Secret == "" || key.Application.Enabled {
		t.Fatal("rotation must only issue a key")
	}
	active := h.edit(t, appChange(key.Application, "enable")).Application
	grant := verified(clientGrant(active, h.scope(m, op))).Grant
	if grant == nil || grant.State != "active" {
		t.Fatal("missing grant")
	}
	revoke := appChange(active, "revoke")
	revoke.GrantID = grant.ID
	h.edit(t, revoke)
	h.state(t, *grant, "revoked")
	if disabled := h.edit(t, appChange(active, "disable")); disabled.Application.HasKey || disabled.Application.Enabled {
		t.Fatal("machine still enabled or retained key")
	}
}

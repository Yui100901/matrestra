//go:build iot || rooms || flows || complete

package host

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	clients "github.com/Yui100901/matrestra/internal/modules/clients/app"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func clientRights() []string {
	return []string{"clients.read", "clients.create", "clients.manage", "clients.keys", "clients.grant", "scenes.share", "scenes.observe", "scenes.subscribe"}
}

type clientLab struct {
	*roomLab
	registry *clients.Service
}

func withClients(h *roomLab) *clientLab {
	return &clientLab{roomLab: h, registry: clientService(h.ops)}
}

func publicRegistration() api.ClientRegistration {
	return api.ClientRegistration{Kind: "public", Name: "平板", RedirectURI: "com.example.tablet:/callback"}
}

func registerClient(p api.ClientRegistration) api.ClientChange {
	return api.ClientChange{Action: "register", Registration: &p}
}

func appChange(app api.ClientApp, action string) api.ClientChange {
	return api.ClientChange{Action: action, AppID: app.ID, Revision: app.Revision}
}

func clientGrant(app api.ClientApp, g api.ClientScope) api.ClientChange {
	c := appChange(app, "grant")
	c.Scope = &g
	return c
}

func (h *clientLab) scope(user api.Member, o api.SceneOperation) api.ClientScope {
	return api.ClientScope{MemberID: user.ID, ProjectID: h.area.ProjectID, InstanceID: o.Ref.InstanceID, BindingRevision: o.BindingRevision,
		Operations: []api.ClientOperation{{Key: o.Ref.Key, Version: o.Ref.Version, Inputs: o.Inputs}}, ExpiresAt: h.now.Add(time.Hour).UnixMilli(), RatePerMinute: 6, Quota: 40, TimeoutSeconds: 30}
}

func (h *clientLab) previewClient(t *testing.T, c api.ClientChange) (api.ClientImpact, api.ClientApply) {
	t.Helper()
	v, err := h.registry.Preview(h.ctx, c)
	if err != nil {
		t.Fatal("preview", c.Action, err)
	}
	review := api.ClientReview{Change: c}
	if c.Action == "register" || c.Action == "grant" || c.Action == "rotate" {
		review.Proof = operatorProof()
	}
	ticket, err := h.registry.Review(h.ctx, review)
	if err != nil {
		t.Fatal("review", c.Action, err)
	}
	return v, api.ClientApply{Change: c, Token: ticket.Token}
}

func (h *clientLab) edit(t *testing.T, c api.ClientChange) api.ClientResult {
	t.Helper()
	_, in := h.previewClient(t, c)
	out, err := h.registry.Apply(h.ctx, in)
	if err != nil || out.Application.ID == "" || (out.Secret != "") != (c.Action == "rotate") {
		t.Fatal("client change", c.Action, err)
	}
	if x, err := h.registry.Apply(h.ctx, in); err == nil || x.Secret != "" {
		t.Fatal("reused ticket", c.Action, err)
	}
	return out
}

func (h *clientLab) reject(t *testing.T, c api.ClientChange) {
	t.Helper()
	if _, err := h.registry.Preview(h.ctx, c); err == nil {
		t.Fatal("accepted change", c.Action)
	}
}

func (h *clientLab) tablet(t *testing.T) api.ClientApp {
	t.Helper()
	p := publicRegistration()
	p.Name += "-" + rand.Text()
	app := h.edit(t, registerClient(p)).Application
	if app.Enabled || app.HasKey {
		t.Fatal("activated on registration")
	}
	return h.edit(t, appChange(app, "enable")).Application
}

func (h *clientLab) state(t *testing.T, g api.ClientGrant, want string) {
	t.Helper()
	list, err := h.registry.Grants(h.ctx, api.ClientQuery{AppID: g.AppID})
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range list.Items {
		if v.ID == g.ID && v.State == want {
			return
		}
	}
	t.Fatal("grant state", want, list)
}

func (h *clientLab) machine(t *testing.T) (api.Member, api.Binding) {
	t.Helper()
	_, registrar, _ := h.operator(t, "registrar", "iam.members")
	m, err := h.s.AddMember(registrar, api.AddMember{Kind: "application", Handle: "wall", DisplayName: "Wall panel"})
	if err != nil {
		t.Fatal(err)
	}
	role := h.create(t, "panel-rights", "projects.read", "scenes.read", "scenes.run", "scenes.observe", "scenes.subscribe")
	return m, h.bind(t, m, role, domain.Whole)
}

func TestClientRegistrationCredentialsAndDuties(t *testing.T) {
	h := withClients(roomFixture(t, nil, clientRights()...))
	p := publicRegistration()
	_, read, _ := h.operator(t, "reader", "clients.read")
	_, creator, _ := h.operator(t, "author", "clients.create", "clients.read")
	if _, err := h.registry.Preview(read, registerClient(p)); !errors.Is(err, access.ErrDenied) {
		t.Fatal("reader created an application", err)
	}
	if _, err := h.registry.Preview(creator, registerClient(p)); err != nil {
		t.Fatal(err)
	}
	public := h.tablet(t)
	if _, err := h.registry.Preview(creator, appChange(public, "disable")); !errors.Is(err, access.ErrDenied) {
		t.Fatal("creator managed application", err)
	}
	h.reject(t, appChange(public, "rotate"))
	p.MachineID = h.owner.ID
	h.reject(t, registerClient(p))
	p = api.ClientRegistration{Kind: "machine", Name: "面板", MachineID: h.owner.ID}
	h.reject(t, registerClient(p))
	m, _ := h.machine(t)
	p.MachineID = m.ID
	app := h.edit(t, registerClient(p)).Application
	h.reject(t, registerClient(p))
	h.reject(t, appChange(app, "enable"))
	first := h.edit(t, appChange(app, "rotate"))
	if first.Application.Enabled || len(first.Secret) < 48 || !first.Application.HasKey {
		t.Fatal("first rotation")
	}
	app = h.edit(t, appChange(first.Application, "enable")).Application
	if _, err := h.registry.Preview(creator, appChange(app, "rotate")); !errors.Is(err, access.ErrDenied) {
		t.Fatal("creator rotated", err)
	}
	second := h.edit(t, appChange(app, "rotate"))
	if first.Secret == second.Secret || second.Application.KeyVersion != 2 {
		t.Fatal("rotation")
	}
	var hash []byte
	want := sha256.Sum256([]byte(second.Secret))
	if err := h.db.Read().QueryRowContext(t.Context(), "SELECT secret_hash FROM client_apps WHERE id=?", app.ID).Scan(&hash); err != nil || subtle.ConstantTimeCompare(hash, want[:]) != 1 {
		t.Fatal("storage", err)
	}
	for _, ctx := range []context.Context{read, h.ctx} {
		list, err := h.registry.List(ctx, api.ClientQuery{})
		if err != nil || len(list.Apps) != 2 {
			t.Fatal(err)
		}
		match, err := h.registry.List(ctx, api.ClientQuery{AppID: app.ID})
		if err != nil || len(match.Apps) != 1 || match.Apps[0] != second.Application {
			t.Fatal("single application query", err)
		}
		data, _ := json.Marshal(list)
		if strings.Contains(string(data), first.Secret) || strings.Contains(string(data), second.Secret) {
			t.Fatal("credential in inventory")
		}
	}
	stopped := h.edit(t, appChange(second.Application, "disable")).Application
	if stopped.Enabled || stopped.HasKey {
		t.Fatal("disabled machine credential")
	}
	h.reject(t, appChange(stopped, "enable"))
}

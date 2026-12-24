//go:build iot || rooms || complete

package host

import (
	"context"
	"database/sql"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/events"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

func clientDevices(t *testing.T) *clientLab {
	t.Helper()
	return withClients(roomDevices(t, []module.Bundle{events.Bundle}, append(clientRights(), "events.read", "events.subscribe", "telemetry.read", "events.manage")...))
}

func TestClientPublishedSourcesAndBindingRevision(t *testing.T) {
	h := clientDevices(t)
	user, _, _ := h.operator(t, "visitor", "projects.read", "scenes.read", "scenes.run", "scenes.observe", "scenes.subscribe")
	app := h.tablet(t)
	def, layout := h.lamp(t)
	lamp := func(name string) api.SceneBinding {
		return h.link(t, addNode(t, nodeService(h.roleLab), h.ctx, def, name), layout.Roles[0])
	}
	room := h.room(t, layout, "会议室", lamp("甲灯"))
	o := h.publish(t, dimOperation(layout, room))
	g := h.scope(user, o)
	h.reject(t, clientGrant(app, g))
	o.Source = "APP"
	o.Ref.Version++
	g = h.scope(user, o)
	h.reject(t, clientGrant(app, g))
	h.publish(t, o)
	field := api.ClientField{Role: "lamp", Field: "property.brightness"}
	for _, bad := range []api.ClientField{{Role: "other", Field: field.Field}, {Role: "lamp", Field: "action.dim"}, {Role: "lamp", Field: "property.unknown"}} {
		g.Properties = []api.ClientField{bad}
		h.reject(t, clientGrant(app, g))
	}
	g.Properties = []api.ClientField{field}
	g.Events = []api.ClientField{field}
	old := *h.edit(t, clientGrant(app, g)).Grant
	h.state(t, old, "active")
	_, stale := h.previewClient(t, clientGrant(h.tablet(t), g))
	room.Bindings = []api.SceneBinding{lamp("乙灯")}
	h.change(t, api.SceneChange{Action: "bind", Instance: &room})
	if _, err := h.registry.Apply(h.ctx, stale); err == nil {
		t.Fatal("old binding authorized")
	}
	h.state(t, old, "blocked")
}

func TestClientDeliveryResolvesTokenAgain(t *testing.T) {
	h := clientDevices(t)
	h.wireClock()
	w := h.serveClient(t)
	o, terminal := h.single(t, h.sender(t))
	o.Ref.Version++
	o.Source = "APP"
	h.publish(t, o)
	visitor, _, _ := h.operator(t, "delegate", "projects.read", "scenes.read", "scenes.run")
	tablet := h.tablet(t)
	g := *h.edit(t, clientGrant(tablet, h.scope(visitor, o))).Grant
	token := w.exchange(t, w.loginUser(t, visitor), tablet, g)
	var v api.SceneInvocation
	if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		u, err := h.registry.Access(ctx, tx, token)
		if err != nil {
			return err
		}
		v, _, err = h.ops.InvokeApp(ctx, tx, u.Client, callScene(o, `{"brightness":62}`))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if v.Calls[0].Targets[0].State != "queued" || v.AppID != tablet.ID || v.Subject != visitor.ID {
		t.Fatal("application not admitted")
	}
	h.edit(t, appChange(tablet, "disable"))
	noCommand(t, terminal)
	if got := h.result(t, v.ID, "failed").Calls[0].Targets[0]; got.State != "blocked" || got.SentAt != 0 {
		t.Fatal("revoked command dispatched")
	}
}

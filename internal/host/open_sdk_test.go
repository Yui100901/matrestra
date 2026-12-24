//go:build iot || rooms || complete

package host

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/work"
	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/sdk/control"
)

func TestOpenMachineSDKAgainstDevice(t *testing.T) {
	h := clientDevices(t)
	advance := h.wireClock()
	w := h.serveClient(t)
	d, layout := h.lamp(t)
	n := addNode(t, nodeService(h.roleLab), h.ctx, d, "SDK 灯")
	room := h.room(t, layout, "SDK 室", h.link(t, n, layout.Roles[0]))
	client := h.enroll(t, h.sender(t), n)
	op := dimOperation(layout, room)
	op.Source = "APP"
	h.publish(t, op)
	journal := eventService(h.runtime())
	if _, err := journal.Configure(h.ctx, api.Window{NodeID: n.ID, NodeRevision: n.Revision, Key: "brightness", Above: 40, Below: 20, Seconds: 2, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	worker := work.NewWorker(h.bus)
	journal.Register(worker)
	worker.OnError = func(err error) { t.Error(err) }
	worker.Cycle(t.Context())
	machine, _ := h.machine(t)
	app := h.edit(t, registerClient(api.ClientRegistration{Kind: "machine", Name: "门厅服务", MachineID: machine.ID})).Application
	key := h.edit(t, appChange(app, "rotate"))
	app = h.edit(t, appChange(key.Application, "enable")).Application
	scope := h.scope(machine, op)
	scope.Properties = []api.ClientField{{Role: "lamp", Field: "property.brightness"}}
	scope.Events = scope.Properties
	scope.Quota = 1
	g := h.edit(t, clientGrant(app, scope)).Grant
	cfg := control.Config{Origin: w.url, AppID: app.ID, GrantID: g.ID, Transport: w.http.Transport}
	ctx := t.Context()
	session, err := cfg.Machine(ctx, key.Secret)
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := session.Catalog(ctx, room.ID)
	if err != nil || len(catalog.Operations) != 1 || catalog.Operations[0].Key != "dim" {
		t.Fatal("catalog", err)
	}
	if _, err := session.Subscribe(ctx, rand.Text()); !errors.Is(err, control.ErrResync) {
		t.Fatal("unknown cursor", err)
	}
	stream, err := session.Subscribe(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	after := stream.Cursor()
	stream.Close()
	id := rand.Text()
	inputs := json.RawMessage(`{"brightness":61}`)
	a, err := session.Submit(ctx, room.ID, "dim", 1, id, inputs)
	if err != nil {
		t.Fatal(err)
	}
	if retry, err := session.Submit(ctx, room.ID, "dim", 1, id, inputs); err != nil || retry != a {
		t.Fatal("retry", err)
	}
	var httpErr *control.HTTPError
	if _, err := session.Submit(ctx, room.ID, "dim", 1, rand.Text(), inputs); !errors.As(err, &httpErr) || httpErr.Status != 429 || httpErr.Code != "quota_exhausted" || httpErr.RequestID == "" {
		t.Fatal("error details", err)
	}
	cmd, err := client.PullAction(ctx)
	if err != nil || cmd == nil {
		t.Fatal("command", err)
	}
	if _, err := client.ReportResult(ctx, success(cmd)); err != nil {
		t.Fatal(err)
	}
	advance(time.Second)
	if _, err := client.ReportProperty(ctx, device.Observation{ID: rand.Text(), Key: "brightness", Value: json.RawMessage("61"), SampledAt: h.now.UnixMilli(), Sequence: 1, Quality: "good"}); err != nil {
		t.Fatal(err)
	}
	result, err := session.Result(ctx, a.ID)
	if err != nil || result.State != "success" || len(result.Targets) != 1 || result.Targets[0].Confirmation != "confirmed" {
		t.Fatal("result", err)
	}
	p, err := session.Properties(ctx, room.ID)
	if err != nil || len(p.Properties) != 1 || string(p.Properties[0].Value) != "61" {
		t.Fatal("properties", err)
	}
	advance(3 * time.Second)
	worker.Cycle(ctx)
	stream, err = session.Subscribe(ctx, after)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	change, err := stream.Next()
	if err != nil || change.Kind != "sustained" || change.Role != "lamp" || change.Field != "property.brightness" || stream.Cursor() == after {
		t.Fatal("event", err)
	}
	if err := session.Revoke(ctx, key.Secret); err != nil {
		t.Fatal(err)
	}
	if _, err := stream.Next(); err == nil {
		t.Fatal("revoked stream remained open")
	}
	if _, err := session.Result(ctx, a.ID); !errors.Is(err, control.ErrDenied) {
		t.Fatal("revoked result", err)
	}
	noCommand(t, client)
}

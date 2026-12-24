//go:build sensors || complete

package host

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/catalog"
	"github.com/Yui100901/matrestra/internal/modules/https"
	"github.com/Yui100901/matrestra/internal/modules/identity"
	"github.com/Yui100901/matrestra/internal/modules/nodes"
	scope "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/modules/telemetry"
	readings "github.com/Yui100901/matrestra/internal/modules/telemetry/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/module"
	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/sdk/terminal"
)

type sensorLab struct {
	*deviceLab
	svc      *readings.Service
	viewer   context.Context
	client   *terminal.Client
	stop     func()
	advance  func(time.Duration)
	redirect func(terminal.Transport)
}

func sensorDefinition() api.NodeType {
	v := sampleType("房间探头")
	low, high := 0.0, 100.0
	v.Schema.Properties = append(v.Schema.Properties,
		api.FieldSpec{Key: "brightness", Type: "integer", Minimum: &low, Maximum: &high, Unit: "%", FreshSeconds: 15},
		api.FieldSpec{Key: "restricted", Type: "integer", Access: "licensed"})
	v.Schema.Actions = append(v.Schema.Actions, api.ActionSpec{Key: "dim", Confirm: "brightness", Risk: "normal", Access: "free", Inputs: []api.FieldSpec{{Key: "brightness", Type: "integer", Unit: "%", Minimum: &low, Maximum: &high, Required: true}}, Outputs: []api.FieldSpec{}})
	return v
}

func sensorFixture(t *testing.T, extra ...module.Bundle) *sensorLab {
	t.Helper()
	h := featureFixture(t, append([]module.Bundle{catalog.Bundle, nodes.Bundle, identity.Bundle, https.Bundle, telemetry.Bundle}, extra...)...)
	_, manager, _ := h.operator(t, "registrar", "nodes.types", "nodes.define", "nodes.create", "nodes.read", "nodes.manage", "identity.read", "identity.enroll", "identity.revoke")
	inv := nodeService(h)
	ty, err := inv.Publish(manager, api.PublishNodeType{Definition: sensorDefinition()})
	if err != nil {
		t.Fatal(err)
	}
	n := addNode(t, inv, manager, ty, "东侧")
	fixture := makeDeviceLab(t, h, manager, n)
	_, viewer, _ := h.operator(t, "observer", "telemetry.read", "telemetry.desire", "telemetry.history", "telemetry.events")
	advance := h.wireClock()
	send, _, _, stop := startChannel(t, h)
	key, _ := keyPair(t)
	client, err := terminal.New(terminal.Identity{KeyVersion: 1, Capability: n.Version}, key, func(ctx context.Context, packet []byte) (device.Response, error) { return send(ctx, packet) }, func() time.Time { return h.bus.Now() })
	if err != nil {
		t.Fatal(err)
	}
	admission := applyDevice(t, fixture.device, manager, invite(n, 0, client.PublicKey(), false))
	if _, err = client.Enroll(t.Context(), device.Enrollment{Space: fixture.space, TypeID: n.TypeID, Code: admission.Code}); err != nil {
		t.Fatal(err)
	}
	if err = client.Connect(t.Context()); err != nil {
		t.Fatal(err)
	}
	return &sensorLab{fixture, telemetryService(h.runtime()), viewer, client, stop, advance, func(next terminal.Transport) { send = next }}
}
func (h *sensorLab) value(key, val string, seq int64) device.Observation {
	return device.Observation{ID: rand.Text(), Key: key, Value: json.RawMessage(val), SampledAt: h.now.UnixMilli(), Sequence: seq, Quality: "good"}
}
func (h *sensorLab) report(t *testing.T, v device.Observation, want string) device.Stored {
	t.Helper()
	r, err := h.client.ReportProperty(t.Context(), v)
	if err != nil || r.Disposition != want || r.ID != v.ID {
		t.Fatalf("report %s %d got %+v %v", v.Key, v.Sequence, r, err)
	}
	return r
}
func (h *sensorLab) field(t *testing.T, key string) api.PropertyState {
	t.Helper()
	result, err := h.svc.Properties(h.viewer, api.NodeRef{ID: h.node.ID})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range result.Properties {
		if p.Field.Key == key {
			return p
		}
	}
	t.Fatal("missing field", key)
	return api.PropertyState{}
}

func TestHTTPSObservations(t *testing.T) {
	h := sensorFixture(t)
	ctx := t.Context()
	first := h.value("temperature", "31.5", 10)
	saved := h.report(t, first, "current")
	if r := h.report(t, first, "current"); !r.Duplicate || saved.RecordID != r.RecordID {
		t.Fatal("business replay", r)
	}
	changed := first
	changed.Value = json.RawMessage("10")
	if _, err := h.client.ReportProperty(ctx, changed); !errors.Is(err, terminal.Rejection{Code: device.Conflict}) {
		t.Fatal("reused id", err)
	}
	h.advance(time.Second)
	for _, step := range []struct {
		reason string
		edit   func(*device.Observation)
	}{
		{"order", func(v *device.Observation) { v.Sequence = 9 }},
		{"order", func(v *device.Observation) { v.SampledAt = first.SampledAt - 1 }},
		{"history", func(v *device.Observation) { v.History = true }},
		{"retained", func(v *device.Observation) { v.Retained = true }},
		{"quality", func(v *device.Observation) { v.Quality = "bad" }},
		{"stale", func(v *device.Observation) { v.SampledAt = h.now.Add(-120 * time.Second).UnixMilli() }},
	} {
		v := h.value("temperature", "40", 11)
		step.edit(&v)
		h.report(t, v, "history")
		page, err := h.svc.History(h.viewer, api.ObservationsQuery{NodeID: h.node.ID, Key: v.Key})
		if err != nil || len(page.Items) == 0 || page.Items[0].Reason != step.reason {
			t.Fatal(step.reason, err, page)
		}
	}
	if v := h.field(t, "temperature"); v.Actual == nil || v.Actual.ValueJSON != "31.5" || v.Actual.Stale {
		t.Fatal(v)
	}
	for _, bad := range []device.Observation{h.value("level", "0", 11), h.value("brightness", "101", 1), h.value("brightness", "false", 1)} {
		if _, err := h.client.ReportProperty(ctx, bad); !errors.Is(err, terminal.Rejection{Code: device.Invalid}) {
			t.Fatal("invalid report", err)
		}
	}
	if _, err := h.client.ReportProperty(ctx, h.value("restricted", "1", 1)); !errors.Is(err, terminal.Rejection{Code: device.BusinessDenied}) {
		t.Fatal("restricted capability", err)
	}
	e := h.value("alert", `{"hot":true}`, 1)
	if r, err := h.client.ReportEvent(ctx, e); err != nil || r.Disposition != "event" {
		t.Fatal(r, err)
	}
	if page, err := h.svc.Events(h.viewer, api.ObservationsQuery{NodeID: h.node.ID}); err != nil || len(page.Items) != 1 || page.Items[0].ValueJSON != string(e.Value) {
		t.Fatal(page, err)
	}
	if err := h.client.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	if r := h.report(t, first, "current"); !r.Duplicate || saved.RecordID != r.RecordID {
		t.Fatal("cross-session duplicate", r)
	}
	h.report(t, h.value("temperature", "28", 1), "current")
	if items, err := h.svc.History(h.viewer, api.ObservationsQuery{NodeID: h.node.ID}); err != nil || len(items.Items) != 8 {
		t.Fatal("history", len(items.Items), err)
	}
	h.activate(t, "telemetry", false)
	if _, err := h.client.ReportProperty(ctx, h.value("temperature", "27", 2)); !errors.Is(err, terminal.Rejection{Code: device.Unavailable}) {
		t.Fatal("disabled", err)
	}
	if err := h.client.Renew(ctx); err != nil {
		t.Fatal("unrelated delivery blocked", err)
	}
	h.activate(t, "telemetry", true)
	h.stop()
	h.reopen()
	h.s = newAccounts(t, h.lab)
	h.svc = telemetryService(h.runtime())
	if v := h.field(t, "temperature"); v.Actual == nil || v.Actual.ValueJSON != "28" {
		t.Fatal("restart", v)
	}
}

func TestHTTPSObservationConfirmationAndScope(t *testing.T) {
	h := sensorFixture(t)
	viewer, reader := h.account(t, "reader")
	h.bind(t, viewer, h.create(t, "查看单个探头", "telemetry.read"), scope.Scope(h.node))
	if nodes, err := h.svc.Nodes(reader); err != nil || len(nodes) != 1 {
		t.Fatal(nodes, err)
	}
	q := api.ObservationsQuery{NodeID: h.node.ID}
	if _, err := h.svc.History(reader, q); !errors.Is(err, access.ErrDenied) {
		t.Fatal("history leaked", err)
	}
	if _, err := h.svc.Events(reader, q); !errors.Is(err, access.ErrDenied) {
		t.Fatal("events leaked", err)
	}
	if _, err := h.svc.Properties(h.manager, api.NodeRef{ID: h.node.ID}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("registration grants readings", err)
	}
	h.report(t, h.value("brightness", "35", 1), "current")
	target := api.Desire{NodeID: h.node.ID, NodeRevision: h.node.Revision, Key: "brightness", ValueJSON: "60"}
	if _, err := h.svc.Desire(reader, target); !errors.Is(err, access.ErrDenied) {
		t.Fatal("reader wrote target", err)
	}
	if d, err := h.svc.Desire(h.viewer, target); err != nil || d.Confirmed {
		t.Fatal(d, err)
	}
	if _, err := h.svc.Desire(h.viewer, target); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale write", err)
	}
	if v := h.field(t, "brightness"); v.Desired == nil || v.Desired.ValueJSON != "60" || v.Actual == nil || v.Actual.ValueJSON != "35" || v.Desired.Confirmed {
		t.Fatal("state conflated", v)
	}
	h.advance(time.Second)
	old := h.value("brightness", "60", 2)
	old.Retained = true
	h.report(t, old, "history")
	if h.field(t, "brightness").Desired.Confirmed {
		t.Fatal("retained confirmation")
	}
	h.report(t, h.value("brightness", "60", 2), "current")
	if !h.field(t, "brightness").Desired.Confirmed {
		t.Fatal("new confirmation")
	}
	h.advance(15 * time.Second)
	if v := h.field(t, "brightness"); !v.Actual.Stale || v.Desired.Confirmed {
		t.Fatal("expired value", v)
	}
}

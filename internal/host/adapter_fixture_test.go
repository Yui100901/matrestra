//go:build iot || rooms || mqtt || wss || sensors || complete

package host

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	control "github.com/Yui100901/matrestra/internal/modules/actions/app"
	"github.com/Yui100901/matrestra/internal/modules/catalog"
	"github.com/Yui100901/matrestra/internal/modules/identity"
	"github.com/Yui100901/matrestra/internal/modules/nodes"
	"github.com/Yui100901/matrestra/internal/modules/telemetry"
	readings "github.com/Yui100901/matrestra/internal/modules/telemetry/app"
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

func transportFixture(t *testing.T, adapter module.Bundle, start func(*testing.T, *roleLab, api.DeviceResult) (terminal.Transport, func()), extra ...module.Bundle) *sensorLab {
	t.Helper()
	return sensorWithType(t, sensorDefinition(), adapter, start, extra...)
}

func sensorWithType(t *testing.T, definition api.NodeType, adapter module.Bundle, start func(*testing.T, *roleLab, api.DeviceResult) (terminal.Transport, func()), extra ...module.Bundle) *sensorLab {
	t.Helper()
	h := featureFixture(t, append([]module.Bundle{catalog.Bundle, nodes.Bundle, identity.Bundle, adapter, telemetry.Bundle}, extra...)...)
	_, manager, _ := h.operator(t, "registrar", "nodes.types", "nodes.define", "nodes.create", "nodes.read", "nodes.manage", "identity.read", "identity.enroll", "identity.revoke")
	inv := nodeService(h)
	ty, err := inv.Publish(manager, api.PublishNodeType{Definition: definition})
	if err != nil {
		t.Fatal(err)
	}
	n := addNode(t, inv, manager, ty, "东侧")
	fixture := makeDeviceLab(t, h, manager, n)
	_, viewer, _ := h.operator(t, "observer", "telemetry.read", "telemetry.desire", "telemetry.history", "telemetry.events")
	advance := h.wireClock()
	var send terminal.Transport
	key, _ := keyPair(t)
	client, err := terminal.New(terminal.Identity{KeyVersion: 1, Capability: n.Version}, key, func(ctx context.Context, packet []byte) (device.Response, error) { return send(ctx, packet) }, func() time.Time { return h.bus.Now() })
	if err != nil {
		t.Fatal(err)
	}
	admission := applyDevice(t, fixture.device, manager, invite(n, 0, client.PublicKey(), false))
	send, stop := start(t, h, admission)
	if _, err = client.Enroll(t.Context(), device.Enrollment{Space: fixture.space, TypeID: n.TypeID, Code: admission.Code}); err != nil {
		t.Fatal(err)
	}
	if err = client.Connect(t.Context()); err != nil {
		t.Fatal(err)
	}
	return &sensorLab{fixture, telemetryService(h.runtime()), viewer, client, stop, advance, func(next terminal.Transport) { send = next }}
}

func (h *sensorLab) addSensor(t *testing.T, send terminal.Transport, name string) (api.Node, *terminal.Client) {
	t.Helper()
	n := addNode(t, nodeService(h.roleLab), h.manager, api.NodeType{ID: h.node.TypeID, Version: h.node.Version}, name)
	key, _ := keyPair(t)
	other, err := terminal.New(terminal.Identity{KeyVersion: 1, Capability: n.Version}, key, send, h.bus.Now)
	if err != nil {
		t.Fatal(err)
	}
	admission := applyDevice(t, h.device, h.manager, invite(n, 0, other.PublicKey(), false))
	if _, err := other.Enroll(t.Context(), device.Enrollment{Space: h.space, TypeID: n.TypeID, Code: admission.Code}); err != nil {
		t.Fatal(err)
	}
	if err := other.Connect(t.Context()); err != nil {
		t.Fatal(err)
	}
	return n, other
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

func controls(t *testing.T, h *roleLab) *control.Service {
	t.Helper()
	s, err := actionService(t.Context(), h.runtime(), h.key)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
func dim(n api.Node) api.ActionIntent {
	return api.ActionIntent{NodeID: n.ID, NodeRevision: n.Revision, Capability: n.Version, Action: "dim", InputsJSON: `{"brightness":60}`, TimeoutSeconds: 30}
}
func submitAction(t *testing.T, s *control.Service, ctx context.Context, in api.ActionIntent) api.DeviceAction {
	t.Helper()
	v, err := s.Preview(ctx, in)
	if err != nil || v.NodeName == "" || v.ID == "" || v.Intent != in {
		t.Fatal(v, err)
	}
	req := api.ApplyAction{PreviewID: v.ID}
	if v.Risk == "high" {
		if _, err := s.Apply(ctx, req); err == nil {
			t.Fatal("no proof")
		}
		ticket, err := s.Review(ctx, api.ActionReview{PreviewID: v.ID, Proof: operatorProof()})
		if err != nil {
			t.Fatal(err)
		}
		req.Token = ticket.Token
	}
	o, err := s.Apply(ctx, req)
	if err != nil || o.ID == "" || o.State != "queued" || o.Attempt != "" || o.Preview != v {
		t.Fatal(o, err)
	}
	again, err := s.Apply(ctx, req)
	if err != nil || again.ID != o.ID {
		t.Fatal(again, err)
	}
	return o
}
func poll(t *testing.T, h *sensorLab, want string) *device.Command {
	t.Helper()
	cmd, err := h.client.PullAction(t.Context())
	if err != nil || want == "" && cmd != nil || want != "" && (cmd == nil || cmd.OperationID != want || cmd.Target != h.node.ID) {
		t.Fatal("pull", want, cmd, err)
	}
	return cmd
}
func success(cmd *device.Command) device.ActionResult {
	return device.ActionResult{ActionRef: cmd.ActionRef, Execution: device.Execution{Outcome: "succeeded", Outputs: json.RawMessage("{}")}}
}

func currentConnection(t *testing.T, h *sensorLab, channel string) api.Device {
	t.Helper()
	all, err := h.device.List(h.manager)
	if err != nil || len(all) != 1 || !all[0].Online || all[0].Channel != channel || all[0].DetachedAt != 0 {
		t.Fatal("connection", all, err)
	}
	return all[0]
}

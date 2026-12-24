//go:build iot || rooms || complete

package host

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/events"
	"github.com/Yui100901/matrestra/internal/platform/module"
	"github.com/Yui100901/matrestra/internal/platform/work"
	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/sdk/terminal"
)

func reportTemperature(t *testing.T, h *roomLab, c *terminal.Client, val string, seq int64) device.Observation {
	t.Helper()
	reading := device.Observation{ID: rand.Text(), Key: "temperature", Value: json.RawMessage(val), Quality: "good", Sequence: seq, SampledAt: h.now.UnixMilli()}
	if out, err := c.ReportProperty(t.Context(), reading); err != nil || out.Disposition != "current" {
		t.Fatal("telemetry", out, err)
	}
	return reading
}

func TestSceneOnlyFreshBoundEventActivatesOnce(t *testing.T) {
	h := roomDevices(t, []module.Bundle{events.Bundle}, "telemetry.read", "events.read", "events.manage", "events.subscribe")
	advance := h.wireClock()
	send := h.sender(t)
	d := h.deviceType(t, sensorDefinition())
	sensor := api.SceneRole{Key: "sensor", TypeID: d.ID, Capability: d.Version, Count: 1, Fields: []string{"property.temperature"}}
	lamp := api.SceneRole{Key: "lamp", TypeID: d.ID, Capability: d.Version, Count: 1, Fields: []string{"action.dim"}}
	layout := h.layout(t, []api.SceneRole{sensor, lamp}, nil, nil)
	inv := nodeService(h.roleLab)
	n := addNode(t, inv, h.ctx, d, "温度探头")
	light := addNode(t, inv, h.ctx, d, "指示灯")
	room := h.room(t, layout, "状态联动", h.link(t, n, sensor), h.link(t, light, lamp))
	probe, target := h.enroll(t, send, n), h.enroll(t, send, light)
	journal := eventService(h.runtime())
	attachEventRules(journal, startup{ports: &featurePorts{scenes: h.ops}})
	_, err := journal.Configure(h.ctx, api.Window{NodeID: n.ID, NodeRevision: n.Revision, Key: "temperature", Above: 30, Below: 28, Seconds: 60, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	w := work.NewWorker(h.bus)
	journal.Register(w)
	w.OnError = func(err error) { t.Error("events", err) }
	w.Cycle(t.Context())
	op := dimOperation(layout, room)
	op.Source = "RESOURCE_EVENT"
	op.Trigger = &api.SceneTrigger{Role: "sensor", Field: "property.temperature", Kind: "sustained"}
	op.Effects[0].Inputs = []api.SceneArgument{{Key: "brightness", LiteralJSON: "90"}}
	h.publish(t, op)
	h.noCall(t, callScene(op, "{}"))
	high := reportTemperature(t, h, probe, "31", 1)
	advance(59 * time.Second)
	w.Cycle(t.Context())
	noCommand(t, target)
	advance(time.Second)
	w.Cycle(t.Context())
	w.Cycle(t.Context())
	cmd, err := target.PullAction(t.Context())
	if err != nil || cmd == nil || string(cmd.Inputs) != `{"brightness":90}` {
		t.Fatal("event action", err, cmd)
	}
	if _, err := target.ReportResult(t.Context(), success(cmd)); err != nil {
		t.Fatal(err)
	}
	first, err := h.ops.History(h.ctx, api.SceneHistory{InstanceID: room.ID})
	if err != nil || len(first.Items) != 1 || first.Items[0].Source != "RESOURCE_EVENT" {
		t.Fatal("event correlation", first, err)
	}
	h.result(t, first.Items[0].ID, "success")
	feed, err := journal.Feed(h.ctx, api.FeedQuery{NodeID: n.ID, Field: op.Trigger.Field})
	if err != nil || len(feed.Items) != 1 || first.Items[0].EventID != feed.Items[0].ID {
		t.Fatal("event id", feed, err)
	}
	space := makeDeviceLab(t, h.roleLab, h.ctx, n).space
	replay := func() {
		t.Helper()
		if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error { return h.ops.Dispatch(ctx, tx, space, n, feed.Items[0]) }); err != nil {
			t.Fatal(err)
		}
		noCommand(t, target)
	}
	replay()
	op.Ref.Version++
	h.publish(t, op)
	replay() // do not dispatch a recorded event against a new definition
	if out, err := probe.ReportProperty(t.Context(), high); err != nil || !out.Duplicate {
		t.Fatal("replayed sample", err)
	}
	reportTemperature(t, h, probe, "34", 2)
	w.Cycle(t.Context())
	noCommand(t, target)
}

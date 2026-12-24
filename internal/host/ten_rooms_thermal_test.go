//go:build rooms || complete

package host

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/protocol/control"
	"github.com/Yui100901/matrestra/protocol/device"
)

func (h *floorLab) auditCount(t *testing.T, cause, action, target string, want int) {
	t.Helper()
	var n int
	err := h.db.Read().QueryRowContext(t.Context(), `SELECT count(*) FROM audit_records WHERE cause=? AND action=? AND (?='' OR target=?)`, cause, action, target, target).Scan(&n)
	if err != nil || n != want {
		t.Fatalf("audit %s count %d want %d: %v", action, n, want, err)
	}
}

func (h *floorLab) noFan(t *testing.T) {
	t.Helper()
	for i := range h.rooms {
		noCommand(t, h.rooms[i].fan)
	}
}

func (h *floorLab) thermal(t *testing.T, tablet roomClient) {
	t.Helper()
	r := &h.rooms[0]
	sub := h.subscribe(t, tablet.token, "", 200)
	defer sub.body.Close()
	for i := range h.rooms {
		value := "27"
		if i == 0 {
			value = "31"
		} else if i == 1 {
			value = "30"
		}
		reportTemperature(t, h.roomLab, h.rooms[i].probe, value, 1)
	}
	h.advance(59 * time.Second)
	h.worker.Cycle(t.Context())
	h.noFan(t)
	var fanSeq int64
	transition := func(kind, value string) api.DeviceEvent {
		t.Helper()
		for range 3 {
			h.worker.Cycle(t.Context())
		}
		var change control.Event
		if err := json.Unmarshal([]byte(sub.frame(t, "change")), &change); err != nil || change.Kind != kind || change.Role != "probe" || change.Stale {
			t.Fatal("wrong transition", change, err)
		}
		feed, err := h.journal.Feed(h.ctx, api.FeedQuery{NodeID: r.sensor.ID, Field: "property.temperature"})
		if err != nil || len(feed.Items) == 0 || feed.Items[0].Kind != kind {
			t.Fatal("feed", err)
		}
		event := feed.Items[0]
		history, err := h.ops.History(h.ctx, api.SceneHistory{InstanceID: r.instance.ID})
		if err != nil || len(history.Items) != int(fanSeq)+1 {
			t.Fatal("transition count", len(history.Items), err)
		}
		run := history.Items[0]
		if run.Source != "RESOURCE_EVENT" || run.EventID != event.ID || len(run.Calls) != 1 || len(run.Calls[0].Targets) != 1 {
			t.Fatal("trigger lineage")
		}
		root := run.Calls[0]
		want := r.hot.Ref
		if value == "false" {
			want = r.cool.Ref
		}
		if root.Operation != want || root.RunID == "" || root.Targets[0].Role != "fan" {
			t.Fatal("wrong flow")
		}
		cmd, err := r.fan.PullAction(t.Context())
		if err != nil || cmd == nil || cmd.OperationID != root.Targets[0].ID || string(cmd.Inputs) != `{"running":`+value+"}" {
			t.Fatal("fan command", kind, err)
		}
		if _, err := r.fan.ReceiveAction(t.Context(), cmd.ActionRef); err != nil {
			t.Fatal(err)
		}
		if _, err := r.fan.ReportResult(t.Context(), success(cmd)); err != nil {
			t.Fatal(err)
		}
		fanSeq++
		h.advance(time.Second)
		if _, err := r.fan.ReportProperty(t.Context(), device.Observation{ID: rand.Text(), Key: "running", Value: json.RawMessage(value), SampledAt: h.now.UnixMilli(), Sequence: fanSeq, Quality: "good"}); err != nil {
			t.Fatal(err)
		}
		done := h.result(t, run.ID, "success")
		if done.Calls[0].Targets[0].Confirmation != "confirmed" {
			t.Fatal("fan property unconfirmed")
		}
		h.auditCount(t, run.ID, "scenes.accept", "", 1)
		h.auditCount(t, run.ID, "engine.start", root.RunID, 1)
		h.auditCount(t, run.ID, "scenes.target", cmd.OperationID, 1)
		h.auditCount(t, cmd.OperationID, "actions.dispatch", cmd.Target, 1)
		h.auditCount(t, cmd.OperationID, "actions.result.succeeded", cmd.Target, 1)
		t.Logf("room-01 %s event=%s invocation=%s run=%s receipt=%s running=%s confirmed", kind, event.ID, run.ID, root.RunID, cmd.OperationID, value)
		h.noFan(t)
		return event
	}
	h.advance(time.Second)
	first := transition("sustained", "true")
	// Re-running the committed outbox event has no effect, even when the
	// first invocation completed and its device reservation is now free.
	space := h.bearer(t, tablet.token, true).Client.Space
	replay := func() {
		if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error { return h.ops.Dispatch(ctx, tx, space, r.sensor, first) }); err != nil {
			t.Fatal(err)
		}
	}
	replay()
	high := reportTemperature(t, h.roomLab, r.probe, "33", 2)
	if v, err := r.probe.ReportProperty(t.Context(), high); err != nil || !v.Duplicate {
		t.Fatal("duplicate measurement", err)
	}
	for i := range h.rooms[1:] {
		reportTemperature(t, h.roomLab, h.rooms[i+1].probe, "27", 2)
	}
	expired := device.Observation{ID: rand.Text(), Key: "temperature", Value: json.RawMessage("26"), Quality: "good", Sequence: 3, SampledAt: h.now.Add(-121 * time.Second).UnixMilli()}
	if v, err := r.probe.ReportProperty(t.Context(), expired); err != nil || v.Disposition != "history" {
		t.Fatal("expired sample", v.Disposition, err)
	}
	h.advance(61 * time.Second)
	h.worker.Cycle(t.Context())
	replay() // original sample is now stale
	h.noFan(t)
	reportTemperature(t, h.roomLab, r.probe, "28", 4)
	h.worker.Cycle(t.Context())
	h.noFan(t)
	h.advance(time.Second)
	reportTemperature(t, h.roomLab, r.probe, "27", 5)
	transition("recovery", "false")
	reportTemperature(t, h.roomLab, r.probe, "31", 6)
	for i := range h.rooms[1:] {
		reportTemperature(t, h.roomLab, h.rooms[i+1].probe, "27", 3)
	}
	h.advance(60 * time.Second)
	transition("sustained", "true")
	reportTemperature(t, h.roomLab, r.probe, "27", 7)
	transition("recovery", "false")
	for i := range h.rooms[1:] {
		page, err := h.ops.History(h.ctx, api.SceneHistory{InstanceID: h.rooms[i+1].instance.ID})
		if err != nil || len(page.Items) != 0 {
			t.Fatal("cross-room activation", i+2, err)
		}
	}
	t.Log("two high/recovery cycles, zero other-room fan calls, duplicate and stale inputs suppressed")
}

//go:build iot || rooms || complete

package host

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	action "github.com/Yui100901/matrestra/internal/modules/actions/app"
	"github.com/Yui100901/matrestra/internal/modules/events"
	"github.com/Yui100901/matrestra/internal/modules/notices"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
	"github.com/Yui100901/matrestra/protocol/device"
)

// Real loopback TLS transports and durable stores. The lamps, their samples
// and the passage of time are simulated. No hardware is addressed.
type lampPilot struct {
	*batchLab
	observer context.Context
	seq      map[string]int64
	applied  map[string]string
	epoch    int64
}

func (p *lampPilot) sample(t *testing.T, id, level string, retained bool) device.Stored {
	t.Helper()
	p.seq[id]++
	v := device.Observation{ID: rand.Text(), Key: "brightness", Value: json.RawMessage(level), Quality: "good", Sequence: p.seq[id], SampledAt: p.now.UnixMilli(), Retained: retained}
	saved, err := p.clients[id].ReportProperty(t.Context(), v)
	want := "current"
	if retained {
		want = "history"
	}
	if err != nil || saved.RecordID == "" || saved.Disposition != want {
		t.Fatal("sample", saved, err)
	}
	return saved
}

// Record the effect locally before sending any result. This independent
// simulator log is the evidence used during manual reconciliation.
func (p *lampPilot) dim(t *testing.T, cmd *device.Command, level string) {
	t.Helper()
	var input struct{ Brightness json.Number }
	if cmd.Action != "dim" || json.Unmarshal(cmd.Inputs, &input) != nil || input.Brightness.String() != level || p.applied[cmd.OperationID] != "" {
		t.Fatal("wrong or duplicate effect", cmd.Action, input.Brightness)
	}
	p.applied[cmd.OperationID] = input.Brightness.String()
}

func (p *lampPilot) receipt(t *testing.T, item api.BatchItem, level string) api.DeviceAction {
	t.Helper()
	ctx := t.Context()
	c := p.clients[item.NodeID]
	step := func() { p.advance(100 * time.Millisecond) }
	step()
	cmd := p.pull(t, item, true)
	step()
	if ack, err := c.ReceiveAction(ctx, cmd.ActionRef); err != nil || ack.State != "received" || ack.Confirmation != "pending" {
		t.Fatal("receipt", ack, err)
	}
	step()
	p.dim(t, cmd, level)
	p.result(t, cmd, "succeeded")
	p.pull(t, item, false)
	step()
	p.sample(t, item.NodeID, level, true)
	if state, err := c.QueryAction(ctx, cmd.OperationID); err != nil || state.State != "succeeded" || state.Confirmation != "pending" {
		t.Fatal("receipt or retained sample confused with physical state", state, err)
	}
	step()
	fresh := p.sample(t, item.NodeID, level, false)
	a, err := controls(t, p.roleLab).Get(p.observer, api.ActionRef{ID: cmd.OperationID})
	if err != nil || a.Confirmation != "confirmed" || a.ReadingID != fresh.RecordID || a.Attempts != 1 || a.Preview.Channel != item.Channel ||
		!(a.AcceptedAt <= a.SentAt && a.SentAt < a.ReceivedAt && a.ReceivedAt < a.FinishedAt && a.FinishedAt < a.ConfirmedAt) {
		t.Fatal("confirmation timeline", a, err)
	}
	view, err := telemetryService(p.runtime()).Properties(p.observer, api.NodeRef{ID: item.NodeID})
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(view.Properties, func(v api.PropertyState) bool { return v.Field.Key == "brightness" })
	if i < 0 || view.Properties[i].Actual == nil {
		t.Fatal("missing brightness")
	}
	r := view.Properties[i].Actual
	if r.ID != a.ReadingID || r.ValueJSON != level || r.SampledAt != a.ConfirmedAt || r.ReceivedAt != r.SampledAt || r.Stale || r.Generation != cmd.Generation {
		t.Fatal("unrelated reading", r)
	}
	t.Logf("channel=%s wave=%d value=%s sent=+%d received=+%d result=+%d confirmed=+%d ms", item.Channel, item.Wave, level,
		a.SentAt-p.epoch, a.ReceivedAt-p.epoch, a.FinishedAt-p.epoch, a.ConfirmedAt-p.epoch)
	return a
}

func TestBatchPilotThreeChannels(t *testing.T) {
	b := batchFixture(t, 4, true, true, events.Bundle, notices.Bundle)
	_, observer, _ := b.operator(t, "pilot", "nodes.read", "telemetry.read", "telemetry.history", "telemetry.events", "events.read", "events.manage", "events.subscribe", "notices.read", "actions.read", "actions.reconcile", "batches.read")
	p := lampPilot{batchLab: b, observer: observer, seq: map[string]int64{}, applied: map[string]string{}, epoch: b.now.UnixMilli()}
	alarms := eventService(b.runtime())
	worker := work.NewWorker(b.bus)
	worker.OnError = func(err error) { t.Error(err) }
	alarms.Register(worker)
	worker.Cycle(t.Context())
	s := controls(t, b.roleLab)
	b.request.BatchSize = 2
	b.request.InputsJSON = `{"brightness":75}`
	preview := b.preview(t)
	if preview.Summary.Counts.Skipped != 1 || preview.Summary.Waves != 2 {
		t.Fatal(preview.Summary)
	}
	byChannel := map[string]api.BatchItem{}
	for _, v := range preview.Items {
		if v.State == "skipped" {
			if v.Reason != "offline" || v.Attempts != 0 {
				t.Fatal("offline", v)
			}
			continue
		}
		byChannel[v.Channel] = v
	}
	if len(byChannel) != 3 {
		t.Fatal("expected HTTPS, WSS and MQTT")
	}
	for _, channel := range []string{"https", "wss", "mqtt"} {
		v, ok := byChannel[channel]
		if !ok {
			t.Fatal("missing transport", channel)
		}
		if _, err := alarms.Configure(observer, api.Window{NodeID: v.NodeID, NodeRevision: v.NodeRevision, Key: "brightness", Above: 70, Below: 65, Seconds: 1, Enabled: true}); err != nil {
			t.Fatal("window", err)
		}
		if _, err := alarms.Follow(observer, api.Follow{NodeID: v.NodeID, NodeRevision: v.NodeRevision, Field: "property.brightness", Enabled: true}); err != nil {
			t.Fatal("follow", err)
		}
		p.sample(t, v.NodeID, "60", false)
		single := submitAction(t, s, b.actor, dim(api.Node{ID: v.NodeID, Revision: v.NodeRevision, Version: v.Capability}))
		v.OperationID, v.Wave = single.ID, 0
		p.receipt(t, v, "60")
	}
	run := b.apply(t, b.preview(t))
	confirmed := map[string]api.DeviceAction{}
	for wave := int64(1); wave <= 2; wave++ {
		if run.Summary.CurrentWave != wave {
			t.Fatal("unexpected wave", run.Summary)
		}
		for _, v := range run.Items {
			switch {
			case v.Wave > wave:
				b.pull(t, v, false)
			case v.Wave == wave:
				confirmed[v.NodeID] = p.receipt(t, v, "75")
			}
		}
		b.tick(t)
		run = b.get(t, run.Summary.ID)
	}
	if run.Summary.State != "finished" || run.Summary.Counts != (api.BatchCounts{Total: 4, Succeeded: 3, Skipped: 1}) {
		t.Fatal(run.Summary)
	}
	for _, item := range run.Items {
		if item.State == "skipped" {
			continue
		}
		v := confirmed[item.NodeID]
		if item.OperationID != v.ID || item.Confirmation != "confirmed" || item.SentAt != v.SentAt || item.ReceivedAt != v.ReceivedAt || item.FinishedAt != v.FinishedAt ||
			item.ConfirmedAt != v.ConfirmedAt || item.ReadingID != v.ReadingID || item.LateAt != 0 {
			t.Fatal("history disagrees", item)
		}
	}
	history, err := b.svc.List(observer, api.BatchQuery{GroupID: b.group.ID})
	if err != nil || len(history.Items) != 1 || history.Items[0].ID != run.Summary.ID || history.Items[0].Counts != run.Summary.Counts {
		t.Fatal("history", err)
	}
	for range 12 {
		worker.Cycle(t.Context())
	}
	feed, err := alarms.Feed(observer, api.FeedQuery{Mine: true, All: true, AlertsOnly: true})
	if err != nil || len(feed.Items) != 3 {
		t.Fatal("alerts", len(feed.Items), err)
	}
	box := noticeService(b.runtime())
	inbox, err := box.List(observer, api.NoticeQuery{All: true})
	if err != nil || len(inbox.Items) != 3 {
		t.Fatal("inbox", len(inbox.Items), err)
	}
	seen := map[string]bool{}
	for _, v := range feed.Items {
		matched := false
		for _, n := range inbox.Items {
			if n.NodeID == v.NodeID && n.EventID == v.ID {
				matched = true
			}
		}
		if !matched || v.Kind != "sustained" || v.ValueJSON != "" || seen[v.NodeID] || confirmed[v.NodeID].ID == "" {
			t.Fatal("cross-node mixup", v)
		}
		seen[v.NodeID] = true
	}
	if other, err := box.List(b.reader, api.NoticeQuery{All: true}); !errors.Is(err, access.ErrDenied) || len(other.Items) != 0 {
		t.Fatal("leaked alerts", err)
	}
	t.Log("group=2+1 succeeded=3 offline=1 alerts=3 inbox=3")
	lost := p.faults(t, byChannel)
	for i, channel := range []string{"https", "wss", "mqtt"} {
		p.advance(1200 * time.Millisecond)
		p.sample(t, byChannel[channel].NodeID, []string{"76", "82", "77"}[i], false)
	}
	p.console(t, run.Summary.ID, lost.Summary.ID, false)
	p.reconcile(t, lost)
	p.console(t, run.Summary.ID, lost.Summary.ID, true)
}

func (p *lampPilot) reconcile(t *testing.T, lost api.Batch) {
	t.Helper()
	s := controls(t, p.roleLab)
	// The simulator performed HTTPS and lost the reply. It cut WSS after
	// receipt but before the effect. A timeout alone proves neither finding.
	want := map[string]string{"https": "executed", "wss": "not_executed"}
	for i, ch := range []string{"https", "wss"} {
		var id string
		for _, v := range lost.Items {
			if v.Channel == ch && v.State == "unknown" {
				id = v.OperationID
			}
		}
		if id == "" || (p.applied[id] == "55") != (want[ch] == "executed") {
			t.Fatal("check disagrees with local lamp log", ch)
		}
		ticket, err := s.ReviewCheck(p.observer, api.ActionCheck{ID: id, Finding: want[ch], Proof: operatorProof()})
		if err != nil {
			t.Fatal("review", ch, err)
		}
		v, err := s.CheckResult(p.observer, api.ApplyCheck{ID: id, Finding: want[ch], Token: ticket.Token})
		if err != nil || v.State != "unknown" || v.Finding != want[ch] || v.Attempts != 1 {
			t.Fatal("check", ch, v, err)
		}
		// List before opening detail. Nothing should require the operator
		// to refresh a finished run to remove it from their pending work.
		tasks, err := p.svc.Tasks(p.observer, api.TaskQuery{State: "pending"})
		if err != nil || len(tasks.Items) != 1-i {
			t.Fatal("pending after check", ch, tasks, err)
		}
		if i == 0 && (tasks.Items[0].Batch == nil || tasks.Items[0].Batch.Reconciled != 1) {
			t.Fatal("missing partial finding", tasks)
		}
		history, err := p.svc.List(p.observer, api.BatchQuery{GroupID: p.group.ID})
		if err != nil || len(history.Items) != 2 || history.Items[0].ID != lost.Summary.ID ||
			history.Items[0].Reconciled != int64(i+1) || history.Items[0].Counts != lost.Summary.Counts || history.Items[1].Reconciled != 0 {
			t.Fatal("stale history", history, err)
		}
	}
	done, err := p.svc.Tasks(p.observer, api.TaskQuery{State: "finished"})
	if err != nil || len(done.Items) != 1 || done.Items[0].ID != lost.Summary.ID || done.Items[0].Status != "reconciled" ||
		done.Items[0].Batch == nil || done.Items[0].Batch.Counts != lost.Summary.Counts {
		t.Fatal("reconciled task", done, err)
	}
	checked := p.get(t, lost.Summary.ID)
	if checked.Summary.Reconciled != 2 || checked.Summary.Counts != lost.Summary.Counts || checked.Summary.Reason != lost.Summary.Reason {
		t.Fatal("history changed", checked.Summary)
	}
	for i, v := range checked.Items {
		old := lost.Items[i]
		old.Finding = want[old.Channel]
		if old != v {
			t.Fatal("history changed", old, v)
		}
	}
	if len(p.applied) != 8 {
		t.Fatal("expected six normal and two fault-run effects", p.applied)
	}
	t.Log("manual checks HTTPS=executed WSS=not_executed pendingGroups=0 historicalUnknown=2")
}

func (p *lampPilot) faults(t *testing.T, channels map[string]api.BatchItem) api.Batch {
	t.Helper()
	ctx := t.Context()
	p.request.BatchSize = 3
	p.request.InputsJSON = `{"brightness":55}`
	run := p.apply(t, p.preview(t))
	cmds := map[string]*device.Command{}
	for _, v := range run.Items {
		if v.State == "skipped" {
			continue
		}
		cmd := p.pull(t, v, true)
		if _, err := p.clients[v.NodeID].ReceiveAction(ctx, cmd.ActionRef); err != nil {
			t.Fatal("ack", err)
		}
		cmds[v.Channel] = cmd
	}
	if len(cmds) != 3 {
		t.Fatal("fault setup", run.Summary)
	}
	p.dim(t, cmds["https"], "55")
	p.dim(t, cmds["mqtt"], "55")
	p.result(t, cmds["mqtt"], "succeeded")
	redial := p.cutWSS()
	lamp := p.clients[channels["wss"].NodeID]
	if _, err := lamp.PullAction(ctx); err == nil {
		t.Fatal("closed stream")
	}
	p.advance(31 * time.Second)
	p.tick(t)
	lost := p.get(t, run.Summary.ID)
	if lost.Summary.Counts.Unknown != 2 || lost.Summary.Counts.Succeeded != 1 || lost.Summary.Counts.Retryable != 0 {
		t.Fatal("unconfirmed outcomes", lost.Summary)
	}
	redial()
	lamp = p.clients[channels["wss"].NodeID]
	if lamp.SessionDeadline() != 0 {
		t.Fatal("cold start resurrected a session")
	}
	if err := lamp.Connect(ctx); err != nil {
		t.Fatal("WSS reconnect", err)
	}
	if _, err := lamp.ReportResult(ctx, success(cmds["wss"])); err == nil {
		t.Fatal("stale generation")
	}
	p.advance(100 * time.Millisecond)
	p.result(t, cmds["https"], "succeeded")
	settled := p.get(t, run.Summary.ID)
	if settled.Summary.Counts != lost.Summary.Counts {
		t.Fatal("late result rewrote counts")
	}
	for i, v := range settled.Items {
		if v.State == "skipped" {
			continue
		}
		p.pull(t, v, false)
		if v.Channel == "mqtt" {
			continue
		}
		if v.State != "unknown" || v.Attempts != 1 || v.Retryable || v.FinishedAt != lost.Items[i].FinishedAt ||
			(v.Channel == "https" && (v.LateOutcome != "succeeded" || v.LateAt <= v.FinishedAt)) || (v.Channel == "wss" && (v.LateOutcome != "" || v.LateAt != 0)) {
			t.Fatal("unsafe outcome", v)
		}
	}
	if _, err := p.svc.Retry(p.actor, api.BatchRef{ID: run.Summary.ID}); err == nil {
		t.Fatal("blind retry allowed")
	}
	s := controls(t, p.roleLab)
	// The parent owns group reconciliation. A separate manual task for
	// each device would duplicate the same incident in the task list.
	pending, err := p.svc.Tasks(p.observer, api.TaskQuery{State: "pending"})
	if err != nil || len(pending.Items) != 1 || pending.Items[0].ID != run.Summary.ID ||
		pending.Items[0].Batch == nil || pending.Items[0].Batch.Counts.Unknown != 2 {
		t.Fatal("group reconciliation queue", pending, err)
	}
	if manual, err := s.Tasks(p.observer, api.TaskQuery{State: "pending"}); err != nil || manual.Total != 0 {
		t.Fatal("duplicated manual tasks", err)
	}
	for _, v := range settled.Items {
		if v.State != "unknown" {
			continue
		}
		n, err := nodeService(p.roleLab).Detail(p.actor, api.NodeRef{ID: v.NodeID})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.Preview(p.actor, dim(n.Node)); !errors.Is(err, action.ErrReconcile) {
			t.Fatal("new action accepted", err)
		}
	}
	t.Log("faults WSS=cut+coldStart HTTPS=late MQTT=succeeded unknown=2 replay=0 pendingGroups=1")
	return settled
}

func TestBatchPilotRevokeDuringWave(t *testing.T) {
	b := batchFixture(t, 3, true, false)
	b.request.BatchSize = 2
	r := b.apply(t, b.preview(t))
	sent := b.pull(t, r.Items[0], true)
	b.pull(t, r.Items[2], false)
	if err := b.s.Withdraw(b.admin, withdraw(b.grant)); err != nil {
		t.Fatal(err)
	}
	// No sweep yet. The very next pull must see the revoked permission.
	b.pull(t, r.Items[1], false)
	b.result(t, sent, "succeeded")
	b.tick(t)
	b.pull(t, r.Items[2], false)
	last := b.get(t, r.Summary.ID)
	if last.Summary.Reason != "revoked" || last.Summary.State != "finished" || last.Summary.Counts.Skipped != 2 || last.Summary.Counts.Succeeded != 1 ||
		last.Items[0].Attempts != 1 || last.Items[1].Attempts != 0 || last.Items[2].Attempts != 0 {
		t.Fatal("revoked while running", last.Summary, last.Items)
	}
	t.Log("revoked accepted=1 skipped=2 newAttempts=0")
}

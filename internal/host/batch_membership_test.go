//go:build iot || rooms || complete

package host

import (
	"slices"
	"testing"

	"github.com/Yui100901/matrestra/api"
)

// Losing a frozen placement is permanent for the old command. Changing
// the group back before the next poll must not restore its authority.
func TestBatchPilotRestoredMembership(t *testing.T) {
	b := batchFixture(t, 3, true, false)
	run := b.apply(t, b.preview(t))
	channel := make(map[string]string)
	for _, item := range run.Items {
		channel[item.NodeID] = item.Channel
	}
	original := b.group.Members
	b.group.Members = []api.NodePlacement{}
	for _, m := range original {
		switch channel[m.ID] {
		case "https":
			continue
		case "wss":
			m.SceneRole = "备用灯"
		}
		b.group.Members = append(b.group.Members, m)
	}
	nodes := nodeService(b.roleLab)
	b.group = saveGroup(t, nodes, b.actor, b.group)
	b.group.Members = original
	b.group = saveGroup(t, nodes, b.actor, b.group)

	for _, item := range run.Items {
		if item.Channel == "mqtt" {
			b.result(t, b.pull(t, item, true), "succeeded")
			continue
		}
		cmd, err := b.clients[item.NodeID].PullAction(t.Context())
		if err != nil {
			t.Fatal(item.Channel, err)
		}
		if cmd != nil {
			t.Error(item.Channel, "issued a command after restoring a removed or reassigned member")
		}
	}
	if t.Failed() {
		return
	}
	done := b.get(t, run.Summary.ID)
	if done.Summary.Counts != (api.BatchCounts{Total: 3, Succeeded: 1, Skipped: 2}) {
		t.Fatal("unexpected counts", done.Summary.Counts)
	}
	for _, item := range done.Items {
		if item.Channel != "mqtt" && (item.State != "skipped" || item.Attempts != 0 || item.SentAt != 0) {
			t.Fatal(item.Channel, item.State, item.Attempts)
		}
		b.pull(t, item, false)
	}
	b.freeze(t)
	fresh := b.apply(t, b.preview(t))
	for _, item := range fresh.Items {
		b.result(t, b.pull(t, item, true), "succeeded")
		b.pull(t, item, false)
	}
	if b.get(t, fresh.Summary.ID).Summary.Counts.Succeeded != 3 {
		t.Fatal("fresh approval did not release all three devices")
	}
	t.Log("initial: HTTPS removed+restored=0 WSS reassigned+restored=0 MQTT unchanged=1; fresh approval=3")
}

func TestBatchPilotRejoinedBeforeNextWave(t *testing.T) {
	b := batchFixture(t, 3, false, false)
	b.request.BatchSize = 1
	run := b.apply(t, b.preview(t))
	first := b.pull(t, run.Items[0], true)
	original := b.group.Members
	b.group.Members = slices.DeleteFunc(slices.Clone(original), func(m api.NodePlacement) bool {
		return m.ID != run.Items[2].NodeID
	})
	nodes := nodeService(b.roleLab)
	b.group = saveGroup(t, nodes, b.actor, b.group)
	b.group.Members = original
	b.group = saveGroup(t, nodes, b.actor, b.group)

	b.restart(t)
	b.pull(t, run.Items[0], false)
	b.result(t, first, "succeeded")
	b.tick(t)
	after := b.get(t, run.Summary.ID)
	if after.Items[0].State != "succeeded" || after.Items[0].Attempts != 1 || after.Items[1].State != "skipped" || after.Items[1].Attempts != 0 {
		t.Fatal("after restart", after.Items[0].State, after.Items[0].Attempts, after.Items[1].State, after.Items[1].Attempts)
	}
	if after.Summary.State != "paused" || after.Summary.Reason != "threshold" {
		t.Fatal("expected a pause before the third wave", after.Summary.State, after.Summary.Reason)
	}
	b.pull(t, run.Items[1], false)
	b.pull(t, run.Items[2], false)
	continued := b.change(t, after, "continue")
	b.result(t, b.pull(t, continued.Items[2], true), "succeeded")
	if got := b.get(t, run.Summary.ID).Summary.Counts; got != (api.BatchCounts{Total: 3, Succeeded: 2, Skipped: 1}) {
		t.Fatal(got)
	}
	t.Log("restart: sent=1 replay=0 rejoined next wave=0 paused=true unchanged after continue=1")
}

//go:build iot || rooms || complete

package host

import (
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
)

func attachSceneRecovery(t *testing.T, h *roomLab, db *lab) {
	t.Helper()
	attachRecovered(t, h.roleLab, db)
	h.ctx = mustLogin(t, h.s, "east", "designer", operatorProof().Password)
	h.ops = sceneService(h.runtime(), startup{})
	h.ops.Actions = controls(t, h.roleLab)
}

func TestRecoverySnapshotSceneReceipt(t *testing.T) {
	h := roomDevices(t, nil)
	advance := h.wireClock()
	post, _, _, stop := startChannel(t, h.roleLab)
	h.ops.Actions = controls(t, h.roleLab)
	op, c := h.single(t, post)
	first := h.run(t, callScene(op, `{"brightness":60}`), "running")
	cmd, err := c.PullAction(t.Context())
	if err != nil || cmd == nil || cmd.OperationID != first.Calls[0].Targets[0].ID {
		t.Fatal("first command", err)
	}
	if _, err := c.ReportResult(t.Context(), success(cmd)); err != nil {
		t.Fatal(err)
	}
	done := h.result(t, first.ID, "success")
	in := callScene(op, `{"brightness":35}`)
	next := h.run(t, in, "running")
	cmd, err = c.PullAction(t.Context())
	if err != nil || cmd == nil || cmd.OperationID != next.Calls[0].Targets[0].ID {
		t.Fatal("second command", err)
	}
	if _, err := c.ReceiveAction(t.Context(), cmd.ActionRef); err != nil {
		t.Fatal(err)
	}
	advance(2 * time.Second)
	if err := h.db.Write(t.Context(), h.ops.Tick); err != nil {
		t.Fatal(err)
	}
	held := h.result(t, next.ID, "running").Calls[0].Targets[0]
	if held.State != "received" || held.SentAt == 0 || held.ReceivedAt == 0 {
		t.Fatal("missing pre-restore receipt", held)
	}
	restore := recoverySnapshot(t, h.lab)
	if _, err := c.ReportResult(t.Context(), success(cmd)); err != nil {
		t.Fatal(err)
	}
	h.result(t, next.ID, "success")
	stop()
	r := restore()
	resumeRecovered(t, r)
	attachSceneRecovery(t, h, r)
	history, err := h.ops.History(h.ctx, api.SceneHistory{InstanceID: op.Ref.InstanceID})
	if err != nil || len(history.Items) != 2 || history.Items[0].ID != next.ID || history.Items[0].State != "unknown" ||
		history.Items[1].ID != done.ID || history.Items[1].State != "success" || history.Items[1].FinishedAt != done.FinishedAt {
		t.Fatal("snapshot lost completed outcome or claimed a new one", err)
	}
	after := h.result(t, next.ID, "unknown").Calls[0].Targets[0]
	if after.State != "unknown" || after.Reason != "restored" || after.ID != held.ID || after.SentAt != held.SentAt || after.ReceivedAt != held.ReceivedAt {
		t.Fatal("lost on-wire evidence", after)
	}
	if h.run(t, in, "unknown").ID != next.ID {
		t.Fatal("duplicate call after resume")
	}
}

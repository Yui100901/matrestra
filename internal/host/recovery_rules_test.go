package host

import (
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func TestRecoverySnapshotDisablesRestoredAutomation(t *testing.T) {
	h := automationLab(t)
	parent, cron := h.draft(t, "CRON")
	cron.Cron, cron.Zone = "* * * * *", "UTC"
	scheduled := h.enable(t, cron)
	child, upstream := h.draft(t, "UPSTREAM")
	upstream.Upstream = parent
	downstream := h.enable(t, upstream)
	run := func(at int64) {
		t.Helper()
		w := work.NewWorker(h.bus)
		h.svc.Register(w)
		w.OnError = func(err error) { t.Fatal(err) }
		w.Cycle(t.Context())
		h.now = time.UnixMilli(at).Add(10 * time.Second)
		for range 5 {
			w.Cycle(t.Context())
		}
	}
	count := func(ref api.GraphRef, want int) {
		t.Helper()
		history, err := h.svc.History(h.operatorCtx, ref)
		if err != nil || len(history) != want {
			t.Errorf("graph runs: got %d, want %d, err=%v", len(history), want, err)
		}
	}
	// The same slot actually ran on the source after the snapshot was taken.
	restore := recoverySnapshot(t, h.lab)
	run(scheduled.NextAt)
	count(parent, 1)
	count(child, 1)
	r := restore()
	resumeRecovered(t, r)
	attachRecovered(t, h.roleLab, r)
	h.svc = graphService(t, h.roleLab)
	h.operatorCtx = mustLogin(t, h.s, "east", "trigger", operatorProof().Password)
	run(scheduled.NextAt + 15000)
	count(parent, 0)
	count(child, 0)
	stopped := func(ref api.GraphRef, original api.GraphRule) api.RuleRef {
		t.Helper()
		page, err := h.svc.Rules(h.operatorCtx, ref)
		if err != nil || len(page.Rules) != 1 {
			t.Fatal("missing rule", err)
		}
		v := page.Rules[0]
		if v.ID != original.ID || v.Enabled || v.NextAt != 0 || v.Revision != original.Revision+1 {
			t.Fatal("restored rule still enabled or lost revision")
		}
		return v.RuleRef
	}
	stopped(child, downstream)
	ref := stopped(parent, scheduled)
	fresh := h.change(t, api.RuleChange{Action: "enable", RuleRef: ref})
	if fresh.NextAt <= h.now.UnixMilli() {
		t.Fatal("missed slot replay")
	}
	run(fresh.NextAt)
	count(parent, 1)
	count(child, 0)
}

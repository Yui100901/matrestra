package host

import (
	"errors"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func TestRecoverySnapshotDeliverySchedules(t *testing.T) {
	t.Run("protection", func(t *testing.T) {
		// A valid fixture credential models an operator reconnecting storage
		// before approving any backup or cleanup schedule. Never run a transfer.
		h, c, _ := maintenanceProtection(t, false)
		key := api.ProtectionQuery{ProjectID: c.ProjectID, Service: c.Service}
		page, err := h.svc.ProtectionPage(h.actor, key)
		if err != nil || page.Config == nil {
			t.Fatal(err)
		}
		policy := *page.Config
		policy.AutoCleanup = true
		saved, err := h.svc.ProtectionSave(h.actor, policy)
		if err != nil {
			t.Fatal(err)
		}
		restore := recoverySnapshot(t, h.lab)
		r := restore()
		resumeRecovered(t, r)
		attachRecovered(t, h.roleLab, r)
		h.svc.Runtime = h.runtime()
		h.actor = mustLogin(t, h.s, "east", "integrator", operatorProof().Password)
		h.now = h.now.Add(2 * time.Minute)
		tick, err := h.worker.Handlers[work.Route{Module: "delivery", Name: "protect_tick"}](h.actor, work.Job{})
		if err != nil {
			t.Fatal(err)
		}
		if err := h.db.Write(h.actor, tick); err != nil {
			t.Fatal(err)
		}
		page, err = h.svc.ProtectionPage(h.actor, key)
		if err != nil || page.Config == nil || !page.Config.AutoCleanup || page.Config.Revision != saved.Revision || len(page.Jobs) != 0 || page.NextAt != 0 || !page.Stale {
			t.Fatalf("restored schedule: jobs=%d stale=%t next=%d err=%v", len(page.Jobs), page.Stale, page.NextAt, err)
		}
		var cleanup int64
		if err := h.db.Read().QueryRowContext(t.Context(), "SELECT cleanup_at FROM delivery_protection WHERE project_id=? AND service=?", c.ProjectID, c.Service).Scan(&cleanup); err != nil || cleanup != 0 {
			t.Fatal("automatic cleanup still scheduled", err)
		}
		saved.AutoCleanup = false
		fresh, err := h.svc.ProtectionSave(h.actor, saved)
		if err != nil || fresh.Revision != saved.Revision+1 {
			t.Fatal("reconnect protection", err)
		}
		page, err = h.svc.ProtectionPage(h.actor, key)
		if err != nil || page.Stale || page.NextAt <= h.now.UnixMilli() {
			t.Fatal("missing fresh schedule", err)
		}
	})
	t.Run("unfinished protection", func(t *testing.T) {
		h, c, _ := maintenanceProtection(t, false)
		key := api.ProtectionQuery{ProjectID: c.ProjectID, Service: c.Service}
		job, err := h.svc.ProtectionStart(h.actor, api.ProtectionCommand{ProjectID: c.ProjectID, Service: c.Service, Kind: "backup", Revision: 1, RequestID: "e12f46a5-e384-41d0-9079-3525f8c09129"})
		if err != nil || job.Status != "queued" {
			t.Fatal("enqueue", err)
		}
		r := recoverySnapshot(t, h.lab)()
		report, err := r.bus.Report(t.Context())
		if err != nil || len(report.Pending) != 1 || report.Pending[0].Kind != "job" {
			t.Fatal("missing job", err)
		}
		// We know the fixture never ran the source worker. The restored
		// module must still retain the original intent for the operator.
		if err := r.bus.Reconcile(t.Context(), report.Pending[0], false); err != nil {
			t.Fatal(err)
		}
		resumeRecovered(t, r)
		attachRecovered(t, h.roleLab, r)
		h.svc.Runtime = h.runtime()
		h.actor = mustLogin(t, h.s, "east", "integrator", operatorProof().Password)
		page, err := h.svc.ProtectionPage(h.actor, key)
		if err != nil || len(page.Jobs) != 1 || page.Jobs[0].ID != job.ID || page.Jobs[0].Status != "review" || page.Jobs[0].Reason != "interrupted" {
			t.Fatal("stale backup job", err)
		}
	})
	t.Run("repository", func(t *testing.T) {
		h := hooksFixture(t)
		poll := h.bindHook(t, api.RepoTrigger{ProjectID: h.set.ProjectID, Alias: "app", Method: "poll", Rule: h.push.Rule, Seconds: 30, Enabled: true})
		r := recoverySnapshot(t, h.lab)()
		resumeRecovered(t, r)
		attachRecovered(t, h.roleLab, r)
		h.svc.Runtime = h.runtime()
		h.actor = mustLogin(t, h.s, "east", "integrator", operatorProof().Password)
		page, err := h.svc.Hooks(h.actor, api.RepoLookup{ProjectID: h.set.ProjectID})
		if err != nil || len(page.Triggers) != 2 {
			t.Fatal("trigger history", err)
		}
		for _, v := range page.Triggers {
			orig := h.push
			if v.ID == poll.ID {
				orig = poll
			}
			orig.Enabled = false
			orig.Revision++
			if v != orig {
				t.Error("trigger not suspended", v.Method)
			}
		}
		if _, err := h.svc.HookApply(h.actor, api.RepoHookApply{Trigger: h.push}); !errors.Is(err, access.ErrConflict) {
			t.Fatal("old trigger revision", err)
		}
		var next int64
		if err := h.db.Read().QueryRowContext(t.Context(), "SELECT next_at FROM delivery_hooks WHERE id=?", poll.ID).Scan(&next); err != nil || next != 0 {
			t.Fatal("repository still scheduled", err)
		}
	})
}

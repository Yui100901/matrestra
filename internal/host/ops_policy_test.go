package host

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func (r *opsLab) preview(t *testing.T, in api.OpsChange) api.OpsPreview {
	t.Helper()
	p, err := r.svc.Preview(r.actor, in)
	if err != nil {
		t.Fatal(in.Action, err)
	}
	return p
}

func (r *opsLab) plan(t *testing.T) api.OpsDefinition {
	t.Helper()
	list, err := r.svc.List(r.actor)
	if err != nil || len(list.Plans) != 1 {
		t.Fatal("plan count", len(list.Plans), err)
	}
	return list.Plans[0].Definition
}

func (r *opsLab) impact(t *testing.T, p api.OpsPreview) api.OpsApply {
	t.Helper()
	if !p.RequiresConfirmation || p.RequiresProof {
		t.Fatal("unexpected risk", p.Action)
	}
	ticket, err := r.svc.Review(r.actor, api.OpsReview{ID: p.ID})
	if err != nil {
		t.Fatal(err)
	}
	return api.OpsApply{ID: p.ID, Token: ticket.Token}
}

func TestOpsDirectRetryAndAuthority(t *testing.T) {
	r := operations(t)
	d := sampleOps()
	d.Kind, d.Command, d.Path, d.Content = "write", "", "test/app.conf", "enabled=false"
	const key = "880b3eee-f501-4b0b-b38e-11b52a089ad1"
	create := api.OpsChange{Action: "save", Definition: d, RequestID: key}
	deny := func(ctx context.Context, p api.OpsPreview) {
		t.Helper()
		if _, err := r.svc.Apply(ctx, api.OpsApply{ID: p.ID}); err == nil {
			t.Fatal("invalid or repeated apply")
		}
	}
	p := r.preview(t, create)
	if p.RequiresConfirmation || p.RequiresProof || p.Targets[0].SSHUser != "ci" {
		t.Fatal("unexpected dispatch or identity")
	}
	other := mustLogin(t, r.s, "east", "operator", operatorProof().Password)
	deny(other, p)
	deny(r.admin, p)
	r.version++
	deny(r.actor, p)
	p = r.preview(t, create)
	r.now = r.now.Add(2 * time.Minute)
	deny(r.actor, p)
	p = r.preview(t, create)
	save := applyOps(t, r.svc, r.actor, create)
	deny(r.actor, p)
	d = r.plan(t)
	if save.PlanID == "" || d.ID != save.PlanID || d.Revision != 1 {
		t.Fatal("duplicate created or overwrote plan")
	}
	d.Name = "手动编辑"
	edit := api.OpsChange{Action: "save", Definition: d}
	stale := r.preview(t, edit)
	applyOps(t, r.svc, r.actor, edit)
	deny(r.actor, stale)
	r.worker.Cycle(t.Context())
	if len(r.calls) != 0 {
		t.Fatal("manual plan executed")
	}
	d = r.plan(t)
	d.Kind, d.Content = "read", ""
	run := api.OpsChange{Action: "run", Definition: d, RequestID: key}
	p = r.preview(t, run)
	read := applyOps(t, r.svc, r.actor, run)
	deny(r.actor, p)
	detail := r.cycle(t, read.RunID)
	if _, err := r.svc.Preview(r.actor, run); !errors.Is(err, access.ErrConflict) {
		t.Fatal("lost run receipt could be replayed with a new preview", err)
	}
	page, err := r.svc.List(r.actor)
	if err != nil || len(page.Runs) != 1 || len(r.calls) != 1 || detail.Results[0].Attempt != 1 || page.Plans[0].NextAt != 0 || page.Plans[0].Definition.Kind != "write" {
		t.Fatal("read duplicated or saved changes", err, r.calls)
	}
	for action, want := range map[string]int{"ops.save": 2, "ops.run": 1, "ops.dispatch": 1, "confirmation.consume": 0, "impact.consume": 0} {
		var count int
		if err = r.db.Read().QueryRow("SELECT count(*) FROM audit_records WHERE action=? AND subject=? AND outcome='ok'", action, detail.Summary.Member).Scan(&count); err != nil || count != want {
			t.Fatal(action, count, err)
		}
	}
	run.RequestID = ""
	p = r.preview(t, run)
	if err = r.s.Withdraw(r.admin, withdraw(r.binding)); err != nil {
		t.Fatal(err)
	}
	deny(r.actor, p)
}

func TestOpsReplacingAndRemovingSchedule(t *testing.T) {
	r := operations(t)
	member, actor, _ := r.operator(t, "scheduler", "ops.read", "ops.command", "ssh.read", "ssh.use")
	r.actor = actor
	d := sampleOps()
	d.Cron, d.Zone, d.Missed = "* * * * *", "UTC", "once"
	create := api.OpsChange{Action: "save", Definition: d}
	if _, err := r.svc.Preview(actor, create); !errors.Is(err, access.ErrDenied) {
		t.Fatal("scheduled without authority", err)
	}
	role := r.create(t, "schedule", "ops.read", "ops.schedule")
	grant := r.bind(t, member, role, domain.Whole)
	applyOps(t, r.svc, actor, create)
	d = r.plan(t)
	d.Missed = "skip"
	update := api.OpsChange{Action: "save", Definition: d}
	p := r.preview(t, update)
	if p.Previous == nil || p.Previous.Missed != "once" || !slices.Equal(p.Previous.Nodes, d.Nodes) {
		t.Fatal("original schedule missing")
	}
	review := r.impact(t, p)
	modified := update
	modified.Definition.Batches = []int{2, 3}
	substitute := r.preview(t, modified)
	if _, err := r.svc.Apply(actor, api.OpsApply{ID: substitute.ID, Token: review.Token}); err == nil {
		t.Fatal("changed batches reused impact")
	}
	applyOps(t, r.svc, actor, update)
	if _, err := r.svc.Apply(actor, review); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale schedule", err)
	}
	d = r.plan(t)
	d.Cron, d.Zone, d.Missed = "", "", ""
	d.Nodes, d.Batches = []string{"replacement"}, []int{1}
	disable := api.OpsChange{Action: "save", Definition: d}
	p = r.preview(t, disable)
	if p.Previous == nil || p.Previous.Missed != "skip" || !slices.Equal(p.Previous.Nodes, sampleOps().Nodes) {
		t.Fatal("missing affected hosts")
	}
	review = r.impact(t, p)
	if err := r.s.Withdraw(r.admin, withdraw(grant)); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.Preview(actor, disable); !errors.Is(err, access.ErrDenied) {
		t.Fatal("disabled old schedule without authority", err)
	}
	r.bind(t, member, role, domain.Whole)
	if _, err := r.svc.Apply(actor, review); err == nil {
		t.Fatal("replacement grant revived impact")
	}
	applyOps(t, r.svc, actor, disable)
	r.now = r.now.Add(3 * time.Minute)
	for range 3 {
		r.worker.Cycle(t.Context())
	}
	page, err := r.svc.List(actor)
	if err != nil || len(page.Plans) != 1 || page.Plans[0].NextAt != 0 || len(page.Ticks) != 0 || len(r.calls) != 0 {
		t.Fatal("old schedule still active", err)
	}
}

func TestOpsPlanEditCanBlockUnfinishedRuns(t *testing.T) {
	r := operations(t)
	applyOps(t, r.svc, r.actor, api.OpsChange{Action: "save", Definition: sampleOps()})
	d := r.plan(t)
	edit := api.OpsChange{Action: "save", Definition: d}
	edit.Definition.Name = "调整手动方案"
	old := r.preview(t, edit)
	id := applyOps(t, r.svc, r.actor, api.OpsChange{Action: "run", Definition: d}).RunID
	if _, err := r.svc.Apply(r.actor, api.OpsApply{ID: old.ID}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("newly active run not detected", err)
	}
	p := r.preview(t, edit)
	if len(p.Affected) != 1 || p.Affected[0].ID != id || !slices.Equal(p.Affected[0].Nodes, d.Nodes) {
		t.Fatal("affected run not listed")
	}
	token := r.impact(t, p)
	r.unknown = "a"
	run := r.cycle(t, id)
	if _, err := r.svc.Apply(r.actor, token); !errors.Is(err, access.ErrConflict) {
		t.Fatal("run advanced but old confirmation survived", err)
	}
	applyOps(t, r.svc, r.actor, edit)
	applyOps(t, r.svc, r.actor, api.OpsChange{Action: "resolve", Run: run.Summary.OpsRef, Node: "a", Outcome: "success", Evidence: "case-71"})
	checked := r.cycle(t, id)
	if checked.Summary.Unconfirmed != 0 || len(r.calls) != 1 {
		t.Fatal("resolution lost or repeated dispatch")
	}
	for _, action := range []string{"resume", "retry"} {
		if _, err := r.svc.Preview(r.actor, api.OpsChange{Action: action, Run: checked.Summary.OpsRef}); !errors.Is(err, access.ErrConflict) {
			t.Fatal("obsolete pause must be explicitly closed", action, err)
		}
	}
	if v := r.cycle(t, id); v.Summary.Status != "paused" || len(r.calls) != 1 {
		t.Fatal("stale plan released without confirmation", v.Summary)
	}
}

// #426: showing the conflict must not implicitly release a paused run or
// start a replacement schedule, even when its old credentials have changed.
func TestOpsStalePausedScheduleOverlap(t *testing.T) {
	r := operations(t)
	r.fail = "a"
	d := sampleOps()
	d.Cron, d.Zone, d.Missed = "* * * * *", "UTC", "once"
	applyOps(t, r.svc, r.actor, api.OpsChange{Action: "save", Definition: d})
	r.worker.Cycle(t.Context())
	step := func() api.OpsPage {
		t.Helper()
		r.now = r.now.Add(time.Minute)
		for range 4 {
			r.worker.Cycle(t.Context())
		}
		l, err := r.svc.List(r.actor)
		if err != nil || len(l.Runs) != 1 || len(l.Ticks) == 0 || l.Runs[0].Status != "paused" || len(r.calls) != 1 {
			t.Fatal("paused run was displaced", err, l.Runs)
		}
		return l
	}
	l := step()
	resume := api.OpsChange{Action: "resume", Run: l.Runs[0].OpsRef}
	early := r.impact(t, r.preview(t, resume))
	d = l.Plans[0].Definition
	d.Name = "修改定时设置"
	edit := api.OpsChange{Action: "save", Definition: d}
	p := r.preview(t, edit)
	if len(p.Affected) != 1 || p.Affected[0].Status != "paused" || !slices.Equal(p.Affected[0].Nodes, d.Nodes) {
		t.Fatal("missing paused run", p.Affected)
	}
	applyOps(t, r.svc, r.actor, edit)
	if _, err := r.svc.Apply(r.actor, early); !errors.Is(err, access.ErrConflict) {
		t.Fatal("obsolete resume ticket", err)
	}
	if next := step(); next.Ticks[0].Status != "overlap" {
		t.Fatal("old pause skipped")
	}
	r.version++
	d = r.plan(t)
	d.Name = "凭据更新"
	edit.Definition = d
	if p := r.preview(t, edit); len(p.Affected) != 1 || p.Affected[0].PlanRevision != 1 {
		t.Fatal("older unresolved run not disclosed")
	}
	applyOps(t, r.svc, r.actor, edit)
	for _, action := range []string{"retry", "resume"} {
		resume.Action = action
		if _, err := r.svc.Preview(r.actor, resume); !errors.Is(err, access.ErrConflict) {
			t.Fatal("retried with a changed credential", err)
		}
	}
	if next := step(); next.Ticks[0].Status != "overlap" {
		t.Fatal("overlap protection lost")
	}
}

func TestOpsLifecycleRecoveryUsesFrozenRisk(t *testing.T) {
	for _, kind := range []string{"restart", "offline"} {
		t.Run(kind, func(t *testing.T) {
			r := operations(t)
			d := sampleOps()
			d.Kind, d.Command = kind, ""
			applyOps(t, r.svc, r.actor, api.OpsChange{Action: "save", Definition: d})
			d = r.plan(t)
			bad := d
			bad.Cron, bad.Zone, bad.Missed = "* * * * *", "UTC", "skip"
			if _, err := r.svc.Preview(r.actor, api.OpsChange{Action: "save", Definition: bad}); !errors.Is(err, access.ErrInvalid) {
				t.Fatal("scheduled lifecycle action")
			}
			ch := api.OpsChange{Action: "run", Definition: d}
			p := r.preview(t, ch)
			r.svc.Lifecycle = false
			if _, err := r.svc.Review(r.actor, api.OpsReview{ID: p.ID}); !errors.Is(err, access.ErrInvalid) {
				t.Fatal("disabled lifecycle must fail before proof", err)
			}
			r.svc.Lifecycle = true
			r.fail = "a"
			id := applyOps(t, r.svc, r.actor, ch).RunID
			first := r.cycle(t, id)
			// Simulate a forged read definition on each recovery request.
			read := sampleOps()
			read.Kind, read.Command, read.Path = "read", "", "config"
			recover := func(action string, detail api.OpsDetail, nodes ...string) {
				t.Helper()
				in := api.OpsChange{Action: action, Run: detail.Summary.OpsRef, Definition: read}
				if action == "resolve" {
					in.Node, in.Outcome, in.Evidence = nodes[0], "failed", "ticket-99"
				}
				p := r.preview(t, in)
				if p.Definition.Kind != kind || !p.RequiresConfirmation || p.RequiresProof != (action != "resolve") ||
					p.Run == nil || *p.Run != in.Run || p.Evidence != in.Evidence || p.Outcome != in.Outcome || len(p.Targets) != len(nodes) {
					t.Fatal("incorrect recovery impact", action, p)
				}
				for i, v := range p.Targets {
					if v.Node != nodes[i] || v.Before != "before" || !slices.Contains(v.Services, "service-"+v.Node) {
						t.Fatal("wrong recovery target", v)
					}
				}
				applyOps(t, r.svc, r.actor, in)
			}
			r.fail = ""
			recover("retry", first, "a")
			second := r.cycle(t, id)
			r.unknown = "b"
			recover("resume", second, "b", "c", "d", "e")
			unknown := r.cycle(t, id)
			recover("resolve", unknown, "b")
			checked := r.cycle(t, id)
			if len(r.calls) != 4 || checked.Results[1].Retryable || checked.Results[1].Evidence != "ticket-99" {
				t.Fatal("evidence reissued work")
			}
			if _, err := r.svc.Preview(r.actor, api.OpsChange{Action: "retry", Run: checked.Summary.OpsRef}); !errors.Is(err, access.ErrConflict) {
				t.Fatal("resolved failure was retryable")
			}
			recover("resume", checked, "d", "e")
			if v := r.cycle(t, id); v.Summary.Status != "failed" || len(r.calls) != 6 {
				t.Fatal("unexpected lifecycle dispatch", v.Summary)
			}
		})
	}
}

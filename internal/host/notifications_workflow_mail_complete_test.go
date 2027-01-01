//go:build complete

package host

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine"
	graphs "github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/modules/notifications"
	"github.com/Yui100901/matrestra/internal/modules/vault"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func TestNotificationWorkflowMail(t *testing.T) {
	h := newProjectLab(t, engine.Bundle, vault.Bundle, notifications.Bundle)
	project := h.workspace(t, "执行演练").ProjectID
	g := graphService(t, h.roleLab)
	g.CheckProject = h.service.CheckGraphProject
	m := mailFixture(t, h.roleLab)
	ports := featurePorts{engine: g}
	ports.attachNotifications(m.service)
	_, edit, grant := h.operator(t, "workflowauthor", "engine.create", "engine.edit", "engine.read", "engine.publish", "engine.run", "engine.invoke", "engine.rules", "projects.read", "projects.manage")
	author, err := h.s.Me(edit)
	if err != nil {
		t.Fatal(err)
	}
	space := author.Space.ID
	lab := ruleLab{roleLab: h.roleLab, operatorCtx: edit, binding: grant, svc: g, space: space}
	draft := graphExample()
	draft.Nodes[0].Sources = []string{"MANUAL", "API"}
	in := api.SaveGraph{Name: "私有运行名称", ProjectID: project, Draft: draft}
	d, err := g.Save(edit, in)
	if err != nil {
		t.Fatal(err)
	}
	in.ID, in.Revision, in.ProjectID = d.ID, d.Revision, ""
	preview, err := g.Preview(edit, in)
	if err != nil || preview.Plan == nil {
		t.Fatal(err, preview.Issues)
	}
	v, err := g.Publish(edit, api.PublishGraph{ID: d.ID, Revision: d.Revision, Digest: preview.Plan.Digest})
	if err != nil {
		t.Fatal(err)
	}
	rule := lab.enable(t, api.RuleSpec{GraphID: d.ID, Version: v.Version, Entry: "start", Source: "API", Inputs: []api.GraphValue{}})
	inputs := []api.GraphValue{{Name: "n", Value: "1"}}
	invoke := func(key string) string {
		t.Helper()
		out, err := g.Invoke(edit, api.RuleInvoke{RuleRef: rule.RuleRef, Key: key, Inputs: inputs})
		if err != nil || out.Reason != "started" || out.RunID == "" {
			t.Fatal("invoke", err, out)
		}
		return out.RunID
	}
	reader, ctx, _ := h.operator(t, "autowatcher", "notifications.receive", "projects.read")
	role := h.create(t, "单条结果", "engine.read")
	binding := h.bind(t, reader, role, graphs.Scope(d.ID))
	const address = "workflow@example.org"
	email := m.verify(t, ctx, address)
	on, off := true, false
	other := m.verify(t, m.sender, "sender@example.org")
	if _, err = m.service.Preferences(m.sender, api.EmailPreferences{Revision: other.Revision, Workflows: &on}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("no scope", err)
	}
	preferences := func(enable *bool, minimum string) {
		t.Helper()
		updated, e := m.service.Preferences(ctx, api.EmailPreferences{Revision: email.Revision, Workflows: enable, Minimum: minimum})
		if e != nil || updated.Workflows != (enable != nil && *enable || enable == nil && email.Workflows) {
			t.Fatal("preference", e)
		}
		email = updated
	}
	subscribe := func(rules ...api.NotificationWorkflowRule) {
		t.Helper()
		page, e := m.service.Inbox(ctx, api.NotificationInboxQuery{Source: "workflows"})
		if e != nil {
			t.Fatal(e)
		}
		p := page.Subscription
		p.Workflows = append([]api.NotificationWorkflowRule{}, rules...)
		if _, e = m.service.Subscribe(ctx, p); e != nil {
			t.Fatal("subscription", e)
		}
	}
	check := func(want int) {
		t.Helper()
		before := len(m.sent)
		m.tick(t)
		m.tick(t)
		if len(m.sent) != before+want {
			t.Fatalf("delivered %d, want %d", len(m.sent)-before, want)
		}
		if want > 0 && (m.sent[before].To != address || m.sent[before].Kind != "workflow" || m.sent[before].Code != "") {
			t.Fatal("wrong automatic outcome recipient or body")
		}
	}
	all := api.NotificationWorkflowRule{ProjectID: project, Mode: "all"}
	failures := api.NotificationWorkflowRule{ProjectID: project, GraphID: d.ID, Mode: "failure"}
	subscribe(all)
	invoke("inbox-only")
	check(0)
	preferences(&on, "normal")
	if run, e := g.Start(edit, api.StartGraph{GraphRef: api.GraphRef{ID: d.ID, Version: v.Version}, Entry: "start", Key: "manual", Inputs: inputs}); e != nil || run.Status != "success" {
		t.Fatal("manual", e, run.Status)
	}
	check(0)
	first := invoke("first")
	if err = h.db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error { return g.NotifyWorkflow(ctx, tx, space, first, "success") }); err != nil && !errors.Is(err, work.ErrUnavailable) {
		t.Fatal(err)
	}
	check(1)
	subscribe(failures, all)
	invoke("override")
	check(0)
	subscribe(all)
	preferences(nil, "failure")
	invoke("threshold")
	check(0)
	preferences(nil, "normal")
	invoke("changed-rule")
	subscribe()
	subscribe(all)
	check(0)
	invoke("changed-email")
	preferences(&off, "")
	preferences(&on, "")
	check(0)
	// Supply the same terminal transitions used by the review worker.
	// Stored status must be rechecked if review ends before delivery.
	status := func(run, kind string) {
		t.Helper()
		if err := h.db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
			if _, e := tx.ExecContext(ctx, "UPDATE engine_runs SET status=?,updated_at=? WHERE space_id=? AND id=?", kind, h.now.UnixMilli(), space, run); e != nil {
				return e
			}
			e := g.NotifyWorkflow(ctx, tx, space, run, kind)
			if errors.Is(e, work.ErrUnavailable) {
				return nil
			}
			return e
		}); err != nil {
			t.Fatal("transition", err)
		}
	}
	subscribe(all, failures)
	stale := invoke("temporary")
	status(stale, "review")
	status(stale, "success")
	check(0)
	failed := invoke("incident")
	status(failed, "failed")
	check(1)
	subscribe(api.NotificationWorkflowRule{ProjectID: project, Mode: "recovery"})
	invoke("recovery")
	check(1)
	invoke("steady")
	check(0)
	subscribe(all)
	invoke("withdrawn")
	if err = h.s.Withdraw(h.admin, withdraw(binding)); err != nil {
		t.Fatal(err)
	}
	h.bind(t, reader, role, graphs.Scope(d.ID))
	check(0)
	page, err := m.service.History(ctx, api.MailQuery{})
	if err != nil || len(page.Items) == 0 || page.Items[0].State != "cancelled" || page.Items[0].Kind != "workflow" {
		t.Fatal("receipt", err, page)
	}
}

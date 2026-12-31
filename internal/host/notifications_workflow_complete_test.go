//go:build complete

package host

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine"
	graphs "github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/modules/notifications"
	"github.com/Yui100901/matrestra/internal/modules/vault"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestNotificationWorkflowInbox(t *testing.T) {
	h := newProjectLab(t, engine.Bundle, vault.Bundle, notifications.Bundle)
	project := h.workspace(t, "演练").ProjectID
	g := graphService(t, h.roleLab)
	g.CheckProject = h.service.CheckGraphProject
	s := inboxFixture(t, h.roleLab, featurePorts{engine: g})
	_, edit, _ := h.operator(t, "workfloweditor", "engine.create", "engine.read", "engine.edit", "engine.publish", "projects.read", "projects.manage")
	publish := func(name string) string {
		in := api.SaveGraph{Name: name, Draft: graphExample(), ProjectID: project}
		d, err := g.Save(edit, in)
		if err != nil {
			t.Fatal(err)
		}
		in.ProjectID, in.ID, in.Revision = "", d.ID, d.Revision
		p, err := g.Preview(edit, in)
		if err != nil || p.Plan == nil {
			t.Fatal(err)
		}
		if _, err = g.Publish(edit, api.PublishGraph{ID: d.ID, Revision: d.Revision, Digest: p.Plan.Digest}); err != nil {
			t.Fatal(err)
		}
		return d.ID
	}
	first, second := publish("打包"), publish("检查")
	account, err := h.s.Me(edit)
	if err != nil {
		t.Fatal(err)
	}
	err = h.db.Write(edit, func(ctx context.Context, tx *sql.Tx) error {
		var n int
		add := func(graph, entry, status string) error {
			n++
			id := "run-" + strconv.Itoa(n)
			_, e := tx.ExecContext(ctx, `INSERT INTO engine_runs(space_id,id,graph_id,version,entry,source,parent,cause,member,actor,request_key,input_digest,status,started_at,finished_at,updated_at,snapshot)
 VALUES(?,?,?,1,?,'SCHEDULE','','private-cause','private-operator','{}',?,'private-digest',?,1,0,?,'private-snapshot')`, account.Space.ID, id, graph, entry, id, status, n)
			return e
		}
		for _, v := range []struct{ graph, entry, status string }{
			{first, "main", "failed"}, {first, "another", "success"}, {first, "main", "cancelled"}, {first, "main", "success"}, {first, "main", "success"},
			{second, "main", "partial"}, {second, "main", "timeout"}, {second, "main", "review"}, {second, "main", "running"},
		} {
			if err := add(v.graph, v.entry, v.status); err != nil {
				return err
			}
		}
		// Filtering after a raw LIMIT would lose both the failure and its recovery.
		for range 205 {
			if err := add(first, "main", "success"); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	reader, ctx, _ := h.operator(t, "watcher", "notifications.receive", "projects.read")
	grant := h.bind(t, reader, h.create(t, "读打包", "engine.read"), graphs.Scope(first))
	q := api.NotificationInboxQuery{Source: "workflows", WorkflowChoices: true}
	page, err := s.Inbox(ctx, q)
	if err != nil || len(page.WorkflowChoices) != 1 || page.WorkflowChoices[0].GraphID != first || page.Unread != 0 || !slices.Contains(page.Sources, "workflows") {
		t.Fatal("discovery", page, err)
	}
	p := page.Subscription
	base := api.NotificationWorkflowRule{ProjectID: project, Mode: "recovery"}
	specific := api.NotificationWorkflowRule{ProjectID: project, GraphID: first, Mode: "failure"}
	for _, rules := range [][]api.NotificationWorkflowRule{{base, base}, {{ProjectID: project, Mode: "other"}}, {{Mode: "all"}}, make([]api.NotificationWorkflowRule, 65)} {
		p.Workflows = rules
		if _, err = s.Subscribe(ctx, p); !errors.Is(err, access.ErrInvalid) {
			t.Fatal("bad rule", err)
		}
	}
	for _, r := range []api.NotificationWorkflowRule{{ProjectID: project, GraphID: second, Mode: "all"}, {ProjectID: "other", GraphID: first, Mode: "all"}} {
		p.Workflows = []api.NotificationWorkflowRule{base, r}
		if _, err = s.Subscribe(ctx, p); !errors.Is(err, access.ErrDenied) {
			t.Fatal("unauthorized", err)
		}
	}
	p.Workflows = []api.NotificationWorkflowRule{base, specific}
	page, err = s.Subscribe(ctx, p)
	if err != nil || page.Unread != 1 || page.Items[0].Kind != "failed" || page.Items[0].Target != "run-1" {
		t.Fatal("override", page, err)
	}
	if _, err = s.Subscribe(ctx, p); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale write", err)
	}
	read := api.NotificationRead{Query: q, IDs: []string{page.Items[0].ID}}
	if page, err = s.ReadNotifications(ctx, read); err != nil || page.Unread != 0 {
		t.Fatal("read", page, err)
	}
	p = page.Subscription
	p.Workflows = []api.NotificationWorkflowRule{base}
	page, err = s.Subscribe(ctx, p)
	if err != nil || page.Total != 2 || page.Unread != 1 || page.Items[0].Kind != "recovered" || page.Items[0].Target != "run-4" {
		t.Fatal("same entry recovery", page, err)
	}
	p = page.Subscription
	p.Workflows = nil
	p.Minimum = "failure"
	page, err = s.Subscribe(ctx, p)
	if err != nil || page.Total != 1 || len(page.Subscription.Workflows) != 1 {
		t.Fatal("legacy update", page, err)
	}
	h.bind(t, reader, h.create(t, "读检查", "engine.read"), graphs.Scope(second))
	page, err = s.Inbox(ctx, q)
	if err != nil || page.Total != 4 || page.Unread != 3 || page.Items[0].Kind != "review" || len(page.WorkflowChoices) != 2 {
		t.Fatal("project coverage", page, err)
	}
	raw, _ := json.Marshal(page)
	if strings.Contains(string(raw), "private-") {
		t.Fatal("inbox disclosed execution details")
	}
	p = page.Subscription
	p.Minimum = "normal"
	p.Workflows = []api.NotificationWorkflowRule{{ProjectID: project, Mode: "all"}}
	page, err = s.Subscribe(ctx, p)
	if err != nil || page.Total != 200 || page.Items[0].Kind != "success" {
		t.Fatal("bounded list", page.Total, err)
	}
	p = page.Subscription
	p.Workflows = []api.NotificationWorkflowRule{specific}
	if _, err = s.Subscribe(ctx, p); err != nil {
		t.Fatal(err)
	}
	if err = h.s.Withdraw(h.admin, withdraw(grant)); err != nil {
		t.Fatal(err)
	}
	page, err = s.Inbox(ctx, q)
	raw, _ = json.Marshal(page)
	if err != nil || page.Total != 0 || len(page.Subscription.Workflows) != 0 || strings.Contains(string(raw), first) {
		t.Fatal("revoked graph", page, err)
	}
	if _, err = s.ReadNotifications(ctx, read); !errors.Is(err, access.ErrDenied) {
		t.Fatal("stale read", err)
	}
	p = page.Subscription
	p.Workflows = []api.NotificationWorkflowRule{}
	if _, err = s.Subscribe(ctx, p); err != nil {
		t.Fatal("unsubscribe", err)
	}
}

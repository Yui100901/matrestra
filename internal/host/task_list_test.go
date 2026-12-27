package host

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/search"
	"github.com/Yui100901/matrestra/internal/platform/tasklist"
)

func TestGraphTasksScopedAndPaged(t *testing.T) {
	h := featureFixture(t, engine.Bundle)
	actor, _ := runner(t, h)
	s := graphService(t, h)
	graph := publishGraph(t, s, actor, graphExample())
	m, viewer := h.account(t, "only_graph")
	role := h.create(t, "单图记录", "engine.read")
	binding := h.bind(t, m, role, contract.Scope(graph.ID))
	for i := range tasklist.Size + 1 {
		_, err := s.Start(actor, api.StartGraph{GraphRef: graph, Entry: "start", Key: fmt.Sprintf("local%d", i), Inputs: []api.GraphValue{{Name: "n", Value: "0"}}})
		if err != nil {
			t.Fatal(err)
		}
	}
	seconds := "60"
	waiting := publishGraph(t, s, actor, graphSequence(api.GraphNode{ID: "delay", Type: "engine.wait", Version: 1, Inputs: []api.GraphInput{{Name: "seconds", Value: &seconds}}}))
	hidden, err := s.Start(actor, api.StartGraph{GraphRef: waiting, Entry: "entry", Key: "wait"})
	if err != nil {
		t.Fatal(err)
	}
	if active, err := s.Tasks(actor, api.GraphTaskQuery{TaskQuery: api.TaskQuery{State: "running"}}); err != nil || len(active.Items) != 1 || active.Items[0].ID != hidden.ID {
		t.Fatal(active, err)
	}
	if active, err := s.Tasks(viewer, api.GraphTaskQuery{TaskQuery: api.TaskQuery{State: "running"}}); err != nil || len(active.Items) != 0 || active.More {
		t.Fatal("hidden task", active, err)
	}
	page, err := s.Tasks(viewer, api.GraphTaskQuery{TaskQuery: api.TaskQuery{State: "finished"}})
	if err != nil || len(page.Items) != tasklist.Size || !page.More {
		t.Fatal(len(page.Items), err)
	}
	seen := map[string]bool{}
	for _, v := range page.Items {
		if v.Object != graph.ID || v.Status != "success" || v.StartedAt != h.now.UnixMilli() || v.UpdatedAt != h.now.UnixMilli() || v.Actor == "" || seen[v.ID] {
			t.Fatal(v)
		}
		seen[v.ID] = true
	}
	last := page.Items[len(page.Items)-1]
	after := api.GraphTaskQuery{TaskQuery: api.TaskQuery{Before: last.UpdatedAt, ID: last.ID}}
	tail, err := s.Tasks(viewer, after)
	if err != nil || len(tail.Items) != 1 || seen[tail.Items[0].ID] || tail.More {
		t.Fatal(tail, err)
	}
	exact := api.GraphTaskQuery{RunID: tail.Items[0].ID}
	if p, err := s.Tasks(viewer, exact); err != nil || p.More || len(p.Items) != 1 || p.Items[0] != tail.Items[0] {
		t.Fatal("run beyond first page", p, err)
	}
	var full api.GraphTaskQuery
	for _, v := range page.Items {
		full.RunIDs = append(full.RunIDs, v.ID)
	}
	if p, err := s.Tasks(viewer, full); err != nil || p.More || len(p.Items) != tasklist.Size || p.Items[tasklist.Size-1] != last {
		t.Fatal("full exact page", len(p.Items), err)
	}
	batch := api.GraphTaskQuery{RunIDs: []string{exact.RunID, hidden.ID, "missing", page.Items[0].ID, exact.RunID}}
	if p, err := s.Tasks(viewer, batch); err != nil || p.More || len(p.Items) != 2 || p.Items[0] != page.Items[0] || p.Items[1] != tail.Items[0] {
		t.Fatal("exact page must deduplicate, scope, and ignore feed position", p, err)
	}
	if p, err := s.Tasks(viewer, api.GraphTaskQuery{RunIDs: []string{"missing", hidden.ID}}); err != nil || p.More || p.Items == nil || len(p.Items) != 0 {
		t.Fatal("hidden batch", p, err)
	}
	for _, id := range []string{hidden.ID, "missing"} {
		if p, err := s.Tasks(viewer, api.GraphTaskQuery{RunID: id}); err != nil || p.Items == nil || len(p.Items) != 0 || p.More {
			t.Fatal("hidden or missing run", p, err)
		}
	}
	h.now = h.now.Add(11 * time.Second)
	if err := s.Cancel(actor, api.RunRef{ID: hidden.ID}); err != nil {
		t.Fatal(err)
	}
	cancelled, err := s.Tasks(actor, api.GraphTaskQuery{RunID: hidden.ID})
	if err != nil || len(cancelled.Items) != 1 || cancelled.Items[0].Status != "cancelled" ||
		cancelled.Items[0].StartedAt != hidden.StartedAt || cancelled.Items[0].UpdatedAt != h.now.UnixMilli() {
		t.Fatal("start time changed with status", cancelled, err)
	}
	for _, invalid := range []api.GraphTaskQuery{
		{RunIDs: []string{}}, {RunIDs: []string{""}}, {RunIDs: []string{strings.Repeat("x", 129)}},
		{RunIDs: make([]string, tasklist.Size+1)}, {RunID: exact.RunID, RunIDs: batch.RunIDs},
		{TaskQuery: after.TaskQuery, RunIDs: batch.RunIDs},
		{TaskQuery: api.TaskQuery{State: "invalid"}}, {TaskQuery: api.TaskQuery{Before: 1}}, {TaskQuery: api.TaskQuery{ID: "fake"}},
		{TaskQuery: after.TaskQuery, RunID: exact.RunID}, {TaskQuery: api.TaskQuery{State: "finished"}, RunID: exact.RunID}, {RunID: strings.Repeat("x", 129)},
	} {
		if _, err := s.Tasks(viewer, invalid); !errors.Is(err, access.ErrInvalid) {
			t.Fatal(err)
		}
	}
	if err := h.s.Withdraw(h.admin, withdraw(binding)); err != nil {
		t.Fatal(err)
	}
	for _, query := range []api.GraphTaskQuery{after, exact, batch} {
		if p, err := s.Tasks(viewer, query); !errors.Is(err, access.ErrDenied) || len(p.Items) != 0 {
			t.Fatal("revoked access", p, err)
		}
	}
}

func TestDeliveryTasksMatchMachineAndProject(t *testing.T) {
	h := newDelivery(t, "delivery.build")
	project := h.set.ProjectID
	me, err := h.s.Me(h.actor)
	if err != nil {
		t.Fatal(err)
	}
	use := api.ProjectUse{ProjectID: project, Purpose: "AUTOMATE", Target: "host", Field: "summary"}
	h.svc.Use = func(_ context.Context, _ *sql.Tx, a access.Subject, v api.ProjectUse) error {
		if a.Member != me.Member.ID || v != use {
			return access.ErrDenied
		}
		return nil
	}
	profile := api.BuildProfile{ID: rand.Text(), Revision: 1, Name: "编译", ProjectID: project, Machine: use, Timeout: 60, Script: "echo test"}
	raw, err := json.Marshal(struct{ Definition api.BuildProfile }{profile})
	if err != nil {
		t.Fatal(err)
	}
	err = h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO delivery_profiles(space_id,project_id,id,revision,snapshot) VALUES(?,?,?,?,?)", me.Space.ID, project, profile.ID, 1, raw); err != nil {
			return err
		}
		for _, v := range []struct{ space, id, node, status string }{{me.Space.ID, "ok", "host", "success"}, {me.Space.ID, "held", "host", "review"}, {me.Space.ID, "past", "old", "failed"}, {"elsewhere", "hidden", "host", "failed"}} {
			result := api.BuildResult{ID: v.id, ProjectID: project, ProfileID: profile.ID, ProfileRevision: 1, NodeID: v.node, Status: v.status, Actor: me.Member.ID, StartedAt: h.now.UnixMilli(), Log: "仅限详情"}
			data, err := json.Marshal(result)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "INSERT INTO delivery_builds(space_id,project_id,id,started_at,status,result,updated_at) VALUES(?,?,?,?,?,?,?)", v.space, project, v.id, result.StartedAt, v.status, data, result.StartedAt); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	overview, err := h.svc.Overview(h.actor, api.DeliveryOverviewQuery{ProjectID: project})
	if err != nil || !overview.CanBuild || overview.CanReadArtifacts || overview.CanReadReleases ||
		len(overview.Builds) != 2 || overview.Builds[0].ID != "held" || overview.Builds[1].ID != "ok" {
		t.Fatal("build overview", overview, err)
	}
	wire, _ := json.Marshal(overview)
	if strings.Contains(string(wire), "仅限详情") || strings.Contains(string(wire), "echo test") {
		t.Fatal("build detail in overview")
	}
	tasks, err := h.svc.Tasks(h.actor, api.TaskQuery{})
	if err != nil || len(tasks.Items) != 2 {
		t.Fatal(tasks, err)
	}
	data, _ := json.Marshal(tasks)
	if strings.Contains(string(data), "仅限详情") {
		t.Fatal("log leak")
	}
	pending, err := h.svc.Tasks(h.actor, api.TaskQuery{State: "pending"})
	if err != nil || len(pending.Items) != 1 || pending.Items[0].ID != "held" {
		t.Fatal(pending, err)
	}
	ref := api.ProjectBuildRef{ProjectID: project, ID: "held"}
	detail, err := h.svc.BuildDetail(h.actor, ref)
	if err != nil || detail.Log != "仅限详情" {
		t.Fatal(err)
	}
	for _, q := range []api.ProjectBuildRef{{ProjectID: project, ID: "hidden"}, {ProjectID: project, ID: "past"}, {ProjectID: "other", ID: "ok"}} {
		if _, err := h.svc.BuildDetail(h.actor, q); !errors.Is(err, access.ErrDenied) {
			t.Fatal(q, err)
		}
	}
	registry := &search.Registry{Runtime: h.runtime()}
	registry.RegisterNames("projects", h.service.ProjectNames)
	registry.Register("delivery", h.svc.FindBuilds, "build")
	lookup(t, registry, h.actor, api.ResourceQuery{Keyword: "编译 demo"}, 2)
	lookup(t, registry, h.actor, api.ResourceQuery{Keyword: "仅限详情"}, 0)
	lookup(t, registry, h.actor, api.ResourceQuery{Keyword: "past"}, 0)
	h.svc.Use = nil
	lookup(t, registry, h.actor, api.ResourceQuery{Keyword: "编译"}, 0)
	if v, err := h.svc.Overview(h.actor, api.DeliveryOverviewQuery{ProjectID: project}); err != nil || len(v.Builds) != 0 {
		t.Fatal("lost machine right in overview", v, err)
	}
	if page, err := h.svc.Tasks(h.actor, api.TaskQuery{}); err != nil || len(page.Items) != 0 {
		t.Fatal("lost machine right", page, err)
	}
	if file, err := h.svc.BuildDetail(h.actor, ref); !errors.Is(err, access.ErrDenied) || file.Log != "" {
		t.Fatal("stale detail", err)
	}
}

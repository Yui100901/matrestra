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

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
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
	if active, err := s.Tasks(actor, api.TaskQuery{State: "running"}); err != nil || len(active.Items) != 1 || active.Items[0].ID != hidden.ID {
		t.Fatal(active, err)
	}
	if active, err := s.Tasks(viewer, api.TaskQuery{State: "running"}); err != nil || len(active.Items) != 0 || active.More {
		t.Fatal("hidden task", active, err)
	}
	page, err := s.Tasks(viewer, api.TaskQuery{State: "finished"})
	if err != nil || len(page.Items) != tasklist.Size || !page.More {
		t.Fatal(len(page.Items), err)
	}
	seen := map[string]bool{}
	for _, v := range page.Items {
		if v.Object != graph.ID || v.Status != "success" || v.UpdatedAt != h.now.UnixMilli() || v.Actor == "" || seen[v.ID] {
			t.Fatal(v)
		}
		seen[v.ID] = true
	}
	last := page.Items[len(page.Items)-1]
	after := api.TaskQuery{Before: last.UpdatedAt, ID: last.ID}
	tail, err := s.Tasks(viewer, after)
	if err != nil || len(tail.Items) != 1 || seen[tail.Items[0].ID] || tail.More {
		t.Fatal(tail, err)
	}
	for _, invalid := range []api.TaskQuery{{State: "invalid"}, {Before: 1}, {ID: "fake"}} {
		if _, err := s.Tasks(viewer, invalid); !errors.Is(err, access.ErrInvalid) {
			t.Fatal(err)
		}
	}
	if err := h.s.Withdraw(h.admin, withdraw(binding)); err != nil {
		t.Fatal(err)
	}
	if p, err := s.Tasks(viewer, after); !errors.Is(err, access.ErrDenied) || len(p.Items) != 0 {
		t.Fatal(p, err)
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
	h.svc.Use = nil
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

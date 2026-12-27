package host

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestOpsPlanHistoryHidesInaccessibleTick(t *testing.T) {
	r := operations(t)
	old := r.pauseSchedule(t)
	d := r.plan(t)
	d.Nodes, d.Batches, d.Name = []string{"z"}, []int{1}, "替换主机"
	d.Kind, d.Command, d.Path = "read", "", "app.conf"
	applyOps(t, r.svc, r.actor, api.OpsChange{Action: "save", Definition: d})
	page, err := r.svc.List(r.actor)
	if err != nil || len(page.Ticks) != 1 || page.Ticks[0].RunID != old.Run.ID {
		t.Fatal(err, page.Ticks)
	}
	me, err := r.s.Me(r.actor)
	if err != nil {
		t.Fatal(err)
	}
	if err = r.s.Withdraw(r.admin, withdraw(r.binding)); err != nil {
		t.Fatal(err)
	}
	r.bind(t, me.Member, r.create(t, "replacement-reader", "ops.read"), nodes.Scope(api.Node{ID: "z", Kind: "server"}))
	page, err = r.svc.List(r.actor)
	if err != nil || len(page.Plans) != 1 || len(page.Runs) != 0 || len(page.Ticks) != 0 || len(page.EarlierRuns) != 0 {
		t.Fatal("stale schedule leaked through new plan", err, page.Ticks)
	}
	history, err := r.svc.PlanRuns(r.actor, api.OpsPlanQuery{Plan: page.Plans[0].Definition.OpsRef})
	if err != nil || len(history.Items) != 0 || history.More {
		t.Fatal("hidden batch", history, err)
	}
}

func TestOpsPlanHistory(t *testing.T) {
	r := operations(t)
	d := api.OpsDefinition{Name: "同一名称", Kind: "read", Nodes: []string{"a"}, Batches: []int{1}, Threshold: 1, Path: "app.conf"}
	applyOps(t, r.svc, r.actor, api.OpsChange{Action: "save", Definition: d})
	d = r.plan(t)
	q := api.OpsPlanQuery{Plan: d.OpsRef}
	if page, err := r.svc.PlanRuns(r.actor, q); err != nil || page.More || page.Items == nil || len(page.Items) != 0 || len(r.calls) != 0 {
		t.Fatal("saving must never create a run", page, err)
	}
	for _, bad := range []api.OpsPlanQuery{
		{}, {Plan: api.OpsRef{ID: d.ID}}, {Plan: q.Plan, Before: 1}, {Plan: q.Plan, ID: "next"},
		{Plan: q.Plan, Before: -1, ID: "next"}, {Plan: q.Plan, Before: 1, ID: "not valid"},
	} {
		if _, err := r.svc.PlanRuns(r.actor, bad); !errors.Is(err, access.ErrInvalid) {
			t.Fatal("bad cursor", err)
		}
	}
	_, other, _ := r.operator(t, "separate", "ops.read", "ops.file_read")
	if p, err := r.svc.PlanRuns(other, q); !errors.Is(err, access.ErrDenied) || len(p.Items) != 0 {
		t.Fatal("another member read the plan", err)
	}
	// All batches have the same start time. A page boundary inside that
	// timestamp must neither lose nor repeat a run.
	ids := []string{}
	for range 21 {
		id := applyOps(t, r.svc, r.actor, api.OpsChange{Action: "run", Definition: d}).RunID
		r.cycle(t, id)
		ids = append(ids, id)
	}
	slices.Sort(ids)
	first, err := r.svc.PlanRuns(r.actor, q)
	if err != nil || !first.More || len(first.Items) != 20 {
		t.Fatal("first", len(first.Items), err)
	}
	for i, v := range first.Items {
		if v.ID != ids[i] || v.PlanID != d.ID || v.Status != "success" {
			t.Fatal("order", i, v)
		}
	}
	last := first.Items[19]
	next, err := r.svc.PlanRuns(r.actor, api.OpsPlanQuery{Plan: d.OpsRef, Before: last.StartedAt, ID: last.ID})
	if err != nil || next.More || len(next.Items) != 1 || next.Items[0].ID != ids[20] {
		t.Fatal("remainder", next, err)
	}

	// Execute a one-off change without saving over the plan.
	r.now = r.now.Add(time.Second)
	change := d
	change.Nodes = []string{"b"}
	recent := applyOps(t, r.svc, r.actor, api.OpsChange{Action: "run", Definition: change}).RunID
	r.cycle(t, recent)
	d.Name = "新名称"
	applyOps(t, r.svc, r.actor, api.OpsChange{Action: "save", Definition: d})
	if p, err := r.svc.PlanRuns(r.actor, q); !errors.Is(err, access.ErrConflict) || len(p.Items) != 0 {
		t.Fatal("stale version", err)
	}
	q.Plan = r.plan(t).OpsRef
	r.fillRecentHistory(t)
	check := func(want string) {
		t.Helper()
		page, err := r.svc.List(r.actor)
		if err != nil || len(page.Plans) != 1 || len(page.EarlierRuns) != 1 || page.EarlierRuns[0].ID != want || page.EarlierRuns[0].Name != change.Name {
			t.Fatal("latest visible", page.EarlierRuns, err)
		}
		hist, err := r.svc.PlanRuns(r.actor, q)
		if err != nil || len(hist.Items) != 20 || hist.Items[0] != page.EarlierRuns[0] {
			t.Fatal("history and directory disagree", err)
		}
	}
	check(recent)
	detail, err := r.svc.Detail(r.actor, api.OpsRef{ID: recent})
	if err != nil || !slices.Equal(detail.Definition.Nodes, change.Nodes) || detail.Definition.Revision != change.Revision {
		t.Fatal("old snapshot", err)
	}
	me, err := r.s.Me(r.actor)
	if err != nil {
		t.Fatal(err)
	}
	if err = r.s.Withdraw(r.admin, withdraw(r.binding)); err != nil {
		t.Fatal(err)
	}
	role := r.create(t, "one-host", "ops.read", "ops.file_read")
	restricted := r.bind(t, me.Member, role, nodes.Scope(api.Node{ID: "a", Kind: "server"}))
	check(ids[0])
	if _, err = r.svc.Detail(r.actor, api.OpsRef{ID: recent}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("hidden historical target", err)
	}
	if err = r.s.Withdraw(r.admin, withdraw(restricted)); err != nil {
		t.Fatal(err)
	}
	r.bind(t, me.Member, role, nodes.Scope(api.Node{ID: "b", Kind: "server"}))
	if p, err := r.svc.PlanRuns(r.actor, q); !errors.Is(err, access.ErrDenied) || len(p.Items) != 0 {
		t.Fatal("hidden current plan", err)
	}
}

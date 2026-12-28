package host

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	inventory "github.com/Yui100901/matrestra/internal/modules/nodes/app"
	opsapp "github.com/Yui100901/matrestra/internal/modules/ops/app"
	"github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type opsGroup struct {
	*opsLab
	group     api.NodeGroup
	request   api.OpsGroupRequest
	inventory *inventory.Service
	reviewer  api.Binding
	servers   []string
	exclude   map[string]string
}

func groupedOps(t *testing.T, count int) *opsGroup {
	t.Helper()
	return groupedOpsFixture(t, count, false)
}

func groupedOpsFixture(t *testing.T, count int, serversOnly bool) *opsGroup {
	t.Helper()
	r := operations(t)
	_, planner, binding := r.operator(t, "planner", "nodes.types", "nodes.define", "nodes.create", "nodes.read", "nodes.manage", "nodes.groups", "ops.read", "ops.command", "ops.file_read", "ops.file_write", "ops.schedule", "ops.reconcile", "ssh.read", "ssh.use")
	_, reviewer, approval := r.operator(t, "reviewer", "nodes.read", "nodes.approve")
	r.actor, r.binding = planner, binding
	s := nodeService(r.roleLab)
	v := &opsGroup{opsLab: r, inventory: s, reviewer: approval, exclude: map[string]string{}}
	r.svc.RequireTargets, r.svc.CheckFrozen, r.svc.Resolve = s.RequireTargets, s.CheckFrozen, inventory.Resolve
	r.svc.Candidate = func(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (contract.Target, string, error) {
		if reason := v.exclude[id]; reason != "" {
			return contract.Target{}, reason, access.ErrDenied
		}
		target, err := r.svc.Freeze(ctx, tx, a, id)
		return target, "", err
	}
	r.protectProduction("none")
	ty := sampleType("服务器")
	ty.Kind = "server"
	host, err := s.Publish(planner, api.PublishNodeType{Definition: ty})
	if err != nil {
		t.Fatal(err)
	}
	g := api.NodeGroup{Name: "业务分组", Servers: serversOnly}
	for i := range count {
		n := addNode(t, s, planner, host, fmt.Sprintf("主机 %d", i+1))
		g.Members = append(g.Members, api.NodePlacement{ID: n.ID, Revision: n.Revision})
		v.servers = append(v.servers, n.ID)
	}
	slices.Sort(v.servers)
	if !serversOnly {
		device := addNode(t, s, planner, nodeType(t, s, planner, "设备"), "传感器")
		g.Members = append(g.Members, api.NodePlacement{ID: device.ID, Revision: device.Revision})
	}
	v.group = saveGroup(t, s, planner, g)
	f, err := s.Freeze(planner, v.group)
	if err != nil {
		t.Fatal(err)
	}
	v.request = api.OpsGroupRequest{SnapshotID: f.ID, Kind: "command"}
	if _, err := r.svc.Expand(planner, v.request); !errors.Is(err, access.ErrDenied) {
		t.Fatal("missing independent approval", err)
	}
	approveTargets(t, s, reviewer, f.ID)
	if _, err := r.svc.Expand(reviewer, v.request); !errors.Is(err, access.ErrDenied) {
		t.Fatal("borrowed snapshot", err)
	}
	return v
}

func (r *opsGroup) definition() api.OpsDefinition {
	d := sampleOps()
	d.SnapshotID = r.request.SnapshotID
	d.Nodes = slices.Clone(r.servers[:4])
	slices.Reverse(d.Nodes)
	d.Batches = []int{1, 2, 1}
	return d
}

func (r *opsGroup) regroup(t *testing.T) {
	t.Helper()
	n := addNode(t, r.inventory, r.actor, nodeType(t, r.inventory, r.actor, "备用类型"), "新增成员")
	r.group.Members = append(r.group.Members, api.NodePlacement{ID: n.ID, Revision: n.Revision})
	r.group = saveGroup(t, r.inventory, r.actor, r.group)
}

func TestOpsGroupExclusionsOrderAndRecovery(t *testing.T) {
	r := groupedOps(t, 9)
	freeze := r.svc.Freeze
	r.svc.Freeze = func(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (contract.Target, error) {
		v, err := freeze(ctx, tx, a, id)
		if id == r.servers[4] {
			v.Binding.Trusted.Fingerprint = "host-" + r.servers[0]
		}
		return v, err
	}
	r.exclude[r.servers[5]], r.exclude[r.servers[6]], r.exclude[r.servers[7]] = "untrusted", "credential", "permission"
	r.protectProduction("host-" + r.servers[8])
	v, err := r.svc.Expand(r.actor, r.request)
	if err != nil || len(v.Targets) != 4 || v.TooMany || v.Group != r.group.Name || v.Revision != r.group.Revision {
		t.Fatal("expansion", v, err)
	}
	var reasons []string
	for _, x := range v.Excluded {
		reasons = append(reasons, x.Reason)
		if x.Reason == "duplicate" && (x.Node != r.servers[4] || x.DuplicateOf != r.servers[0]) {
			t.Fatal("wrong alias", x)
		}
	}
	slices.Sort(reasons)
	if !slices.Equal(reasons, []string{"credential", "duplicate", "not_server", "permission", "production", "untrusted"}) {
		t.Fatal("excluded", reasons)
	}
	read := r.request
	read.Kind = "read"
	if result, err := r.svc.Expand(r.actor, read); err != nil || len(result.Targets) != 5 || result.Targets[4].Node != r.servers[8] {
		t.Fatal("protected read", err)
	}
	d := r.definition()
	d.Threshold = 4
	bad := d
	bad.Threshold = 1
	bad.Nodes, bad.Batches = d.Nodes[:3], []int{3}
	if _, err := r.svc.Preview(r.actor, api.OpsChange{Action: "run", Definition: bad}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("silent omission", err)
	}
	bad.Nodes, bad.Batches = append(slices.Clone(d.Nodes), r.servers[8]), []int{5}
	if _, err := r.svc.Preview(r.actor, api.OpsChange{Action: "run", Definition: bad}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("injected production target", err)
	}
	ch := api.OpsChange{Action: "run", Definition: d}
	p, err := r.svc.Preview(r.actor, ch)
	if err != nil || !slices.Equal(p.Excluded, v.Excluded) || len(p.Targets) != 4 {
		t.Fatal("missing preview", err)
	}
	for i, x := range p.Targets {
		if x.Node != d.Nodes[i] || x.NodeRevision != 1 || x.Batch != []int{1, 2, 2, 3}[i] {
			t.Fatal("order", x)
		}
	}
	r.exclude[r.servers[6]] = "untrusted"
	if _, err = r.svc.Review(r.actor, api.OpsReview{ID: p.ID}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("changed exclusion", err)
	}
	r.unknown = d.Nodes[1]
	id := applyOps(t, r.svc, r.actor, ch).RunID
	r.cycle(t, id)
	run := r.cycle(t, id)
	if run.Summary.Status != "review" || run.Summary.Unconfirmed != 1 || run.Summary.Pending != 1 || len(r.calls) != 3 {
		t.Fatal("unknown did not stop", run.Summary)
	}
	r.regroup(t)
	applyOps(t, r.svc, r.actor, api.OpsChange{Action: "resolve", Run: run.Summary.OpsRef, Node: r.unknown, Outcome: "success", Evidence: "case-42"})
	run = r.cycle(t, id)
	if !slices.Equal(run.Definition.Nodes, d.Nodes) || len(r.calls) != 3 || run.Summary.Unconfirmed != 0 {
		t.Fatal("historic mutation", run.Summary)
	}
	if _, err = r.svc.Preview(r.actor, api.OpsChange{Action: "resume", Run: run.Summary.OpsRef}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("reused group approval", err)
	}
}

func TestOpsGroupChangesBlockSavedAndQueuedWork(t *testing.T) {
	r := groupedOps(t, 4)
	d := r.definition()
	d.Cron, d.Zone, d.Missed = "* * * * *", "UTC", "once"
	plan := applyOps(t, r.svc, r.actor, api.OpsChange{Action: "save", Definition: d}).PlanID
	r.worker.Cycle(t.Context())
	r.now = r.now.Add(2 * time.Minute)
	for range 6 {
		r.worker.Cycle(t.Context())
	}
	if len(r.calls) != 4 || r.calls[0] != d.Nodes[0] || r.calls[3] != d.Nodes[3] {
		t.Fatal("scheduled order", r.calls)
	}
	list, err := r.svc.List(r.actor)
	if err != nil || len(list.Plans) != 1 || list.Plans[0].Definition.ID != plan {
		t.Fatal("saved plan", err)
	}
	ch := api.OpsChange{Action: "run", Definition: list.Plans[0].Definition}
	stripped := ch
	stripped.Definition.SnapshotID = ""
	if _, err := r.svc.Preview(r.actor, stripped); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stripped saved source", err)
	}
	p, err := r.svc.Preview(r.actor, ch)
	if err != nil {
		t.Fatal(err)
	}
	ticket, err := r.svc.Review(r.actor, api.OpsReview{ID: p.ID})
	if err != nil {
		t.Fatal(err)
	}
	id := applyOps(t, r.svc, r.actor, ch).RunID
	r.regroup(t)
	if _, err := r.svc.Apply(r.actor, api.OpsApply{ID: p.ID, Token: ticket.Token}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale confirmation", err)
	}
	if _, err := r.svc.Preview(r.actor, ch); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale plan", err)
	}
	if detail := r.cycle(t, id); detail.Summary.Status != "blocked" || detail.Summary.Pending != 4 {
		t.Fatal("queued", detail.Summary)
	}
	r.now = r.now.Add(2 * time.Minute)
	r.worker.Cycle(t.Context())
	list, err = r.svc.List(r.actor)
	if err != nil || len(list.Ticks) != 2 || list.Ticks[0].Status != "blocked" || len(r.calls) != 4 ||
		!slices.Equal(list.Plans[0].Definition.Nodes, d.Nodes) {
		t.Fatal("stale schedule", err, list.Ticks, r.calls)
	}
}

func TestOpsGroupLimitsAndRevokedApproval(t *testing.T) {
	r := groupedOps(t, 33)
	v, err := r.svc.Expand(r.actor, r.request)
	if err != nil || len(v.Targets) != 33 || !v.TooMany {
		t.Fatal("truncated expansion", err)
	}
	d := r.definition()
	for _, sizes := range [][]int{{8, 8, 8, 8, 1}, {9, 7, 8, 8}, {8, 8, 8, 8}} {
		d.Batches = sizes
		d.Nodes = r.servers
		want := access.ErrInvalid
		if len(sizes) == 4 {
			d.Nodes = d.Nodes[:32]
			if sizes[0] == 8 {
				want = access.ErrConflict
			}
		}
		if _, err := r.svc.Preview(r.actor, api.OpsChange{Action: "run", Definition: d}); !errors.Is(err, want) {
			t.Fatal("unchecked limits", sizes, err)
		}
	}
	r.exclude[r.servers[32]] = "credential"
	id := applyOps(t, r.svc, r.actor, api.OpsChange{Action: "run", Definition: d}).RunID
	if err := r.s.Withdraw(r.admin, withdraw(r.reviewer)); err != nil {
		t.Fatal(err)
	}
	if result := r.cycle(t, id); result.Summary.Status != "blocked" || len(r.calls) != 0 {
		t.Fatal("approval withdrawn after queue", result.Summary)
	}
}

func TestOpsGroupParallelLimit(t *testing.T) {
	r := groupedOps(t, 8)
	invoke := r.svc.Invoke
	type gate struct {
		active, peak atomic.Int32
		ready        chan struct{}
	}
	preflight, dispatch := &gate{ready: make(chan struct{})}, &gate{ready: make(chan struct{})}
	r.svc.Invoke = func(ctx context.Context, call opsapp.Call, guard opsapp.Guard) (api.OpsResult, error) {
		g := dispatch
		if call.Check {
			g = preflight
		}
		active := g.active.Add(1)
		defer g.active.Add(-1)
		for prev := g.peak.Load(); active > prev; prev = g.peak.Load() {
			if g.peak.CompareAndSwap(prev, active) {
				if active == 4 {
					close(g.ready)
				}
				break
			}
		}
		select {
		case <-g.ready:
			return invoke(ctx, call, guard)
		case <-ctx.Done():
			return api.OpsResult{}, ctx.Err()
		case <-time.After(8 * time.Second):
			return api.OpsResult{}, context.DeadlineExceeded
		}
	}
	d := r.definition()
	d.Nodes, d.Batches = r.servers, []int{8}
	id := applyOps(t, r.svc, r.actor, api.OpsChange{Action: "run", Definition: d}).RunID
	detail := r.cycle(t, id)
	if detail.Summary.Status != "success" || len(r.calls) != 8 || preflight.peak.Load() != 4 || dispatch.peak.Load() != 4 {
		t.Fatal("concurrent calls", preflight.peak.Load(), dispatch.peak.Load(), detail.Summary)
	}
}

func TestOpsCumulativeThresholdAcrossWaves(t *testing.T) {
	r := operations(t)
	d := sampleOps()
	d.Threshold = 2
	r.fail = d.Nodes[0]
	id := applyOps(t, r.svc, r.actor, api.OpsChange{Action: "run", Definition: d}).RunID
	if v := r.cycle(t, id); v.Summary.Status != "running" || v.Summary.Failed != 1 {
		t.Fatal("threshold stopped too early", v.Summary)
	}
	r.fail = d.Nodes[1]
	if v := r.cycle(t, id); v.Summary.Status != "paused" || v.Summary.Failed != 2 || v.Summary.Pending != 2 {
		t.Fatal("forgot first batch failure", v.Summary)
	}
}

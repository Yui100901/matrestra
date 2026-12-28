package host

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func TestSSHGroupBaseline(t *testing.T) {
	addr, password, pin := systemHost(t, historyFixture("6.8\ncgroup cgroup2fs\ndocker 5:28.1.1-1\ncompose 2.35.1"))
	a := setupSSHFeatures(t, addr, "operator", password, nil, "nodes.groups", "ssh.collect")
	a.observe(t, pin)
	a.applySSH(t, api.SSHChange{Action: "trust", Identity: a.binding.Observed})
	a.probe(t, "connected")
	addr, password, pin = systemHost(t, historyFixture("5.5"))
	b := registerSSH(t, a.roleLab, a.user, a.actor, addr, "operator", password, "对照机")
	b.observe(t, pin)
	b.applySSH(t, api.SSHChange{Action: "trust", Identity: b.binding.Observed})
	b.probe(t, "connected")
	registry := nodeService(a.roleLab)
	a.svc.InspectionGroup = registry.InspectionGroup
	g := api.NodeGroup{Name: "生产组", Servers: true, Members: []api.NodePlacement{
		{ID: a.binding.NodeID, Revision: a.binding.NodeRevision},
		{ID: b.binding.NodeID, Revision: b.binding.NodeRevision},
	}}
	g = saveGroup(t, registry, a.actor, g)
	view := api.SSHGroupInspectionRequest{Action: "view", GroupID: g.ID, GroupRevision: g.Revision}
	call := func(actor context.Context, in api.SSHGroupInspectionRequest, want error) api.SSHGroupInspection {
		t.Helper()
		out, err := a.svc.GroupInspection(actor, in)
		if !errors.Is(err, want) || err != nil && (len(out.Baselines) != 0 || len(out.Reports) != 0) {
			t.Fatalf("group %s: got %v, want %v", in.Action, err, want)
		}
		return out
	}
	collect := func() []api.SSHInspectionTarget {
		t.Helper()
		a.now = a.now.Add(time.Second)
		var targets []api.SSHInspectionTarget
		for _, lab := range []*sshLab{a, b} {
			c, err := lab.svc.Collect(lab.actor, lab.binding.SSHRef)
			if err != nil {
				t.Fatal(err)
			}
			targets = append(targets, api.SSHInspectionTarget{Target: lab.binding.SSHRef, AttemptedAt: c.AttemptedAt})
		}
		return targets
	}
	in := view
	in.Action, in.Targets = "record", collect()
	bad := in
	bad.Targets = in.Targets[:1]
	call(a.actor, bad, access.ErrInvalid)
	v := call(a.actor, in, nil)
	if !v.CanManage || len(v.Reports) != 1 || len(v.Reports[0].Items) != 2 {
		t.Fatal("incomplete report", v)
	}
	call(a.actor, in, access.ErrConflict)
	confirm := view
	confirm.Action, confirm.ReportID, confirm.ReferenceID = "baseline", v.Reports[0].ID, b.binding.NodeID
	confirm.Fields = []string{"kernel", "swapBytes", "cgroup", "docker", "compose"}
	call(a.actor, confirm, access.ErrInvalid)
	confirm.ReferenceID = a.binding.NodeID
	v = call(a.actor, confirm, nil)
	fact := v.Baselines[0].Sample
	if v.Version != 1 || v.Reports[0].Version != 0 || fact.Kernel != "6.8" || fact.Docker != "5:28.1.1-1" || fact.Compose != "2.35.1" ||
		fact.Cgroup != "cgroup2fs" || fact.SwapBytes == nil || *fact.SwapBytes != 1024*1024 || fact.System != "" || len(fact.Disks) != 0 {
		t.Fatal("wrong approved fields", v)
	}
	call(a.actor, confirm, access.ErrConflict)
	confirm.ExpectedVersion = 1
	call(a.actor, confirm, access.ErrConflict)
	_, reader, _ := a.operator(t, "observer", "nodes.read", "nodes.approve", "ssh.read", "ssh.collect")
	if r := call(reader, view, nil); r.CanManage || len(r.Baselines) != 1 {
		t.Fatal("reader", r)
	}
	call(reader, confirm, access.ErrDenied)
	member, limited, _ := a.operator(t, "limited", "nodes.approve", "nodes.read")
	a.bind(t, member, a.create(t, "only-one", "ssh.read", "ssh.collect"), nodes.Scope(api.Node{Kind: "server", ID: a.binding.NodeID}))
	call(limited, view, access.ErrDenied)
	export := view
	export.Action = "export"
	call(reader, export, access.ErrInvalid)
	export.ReportID = "missing"
	call(reader, export, access.ErrConflict)
	export.ReportID = v.Reports[0].ID
	malformed := export
	malformed.Fields = []string{"kernel"}
	call(reader, malformed, access.ErrInvalid)
	call(limited, export, access.ErrDenied)
	export.ExpectedVersion = 1
	call(reader, export, access.ErrConflict)
	export.ExpectedVersion = 0
	if result := call(reader, export, nil); result.CanManage || len(result.Reports) != 1 || len(result.Baselines) != 0 {
		t.Fatal("first report used a later baseline", result)
	}
	in.ExpectedVersion, in.Targets = 1, collect()
	v = call(a.actor, in, nil)
	confirm.ReferenceID, confirm.Fields, confirm.ReportID = b.binding.NodeID, []string{"kernel"}, v.Reports[0].ID
	v = call(a.actor, confirm, nil)
	if v.Version != 2 || len(v.Baselines) != 2 || v.Baselines[0].Sample.Kernel != "5.5" || v.Baselines[1].Sample.Kernel != "6.8" || v.Reports[0].Version != 1 {
		t.Fatal("replaced history", v)
	}
	if result := call(reader, export, nil); len(result.Reports) != 1 || result.Reports[0].ID != export.ReportID || len(result.Baselines) != 0 {
		t.Fatal("old report included newer records", result)
	}
	export.ReportID, export.ExpectedVersion = v.Reports[0].ID, 1
	if result := call(reader, export, nil); len(result.Reports) != 2 || len(result.Baselines) != 1 || result.Baselines[0].Version != 1 {
		t.Fatal("missing historical comparison", result)
	}
	schedule := view
	schedule.Action, schedule.ExpectedVersion, schedule.IntervalMinutes = "schedule", 2, 1
	call(a.actor, schedule, access.ErrConflict)
	for _, lab := range []*sshLab{a, b} {
		m, err := lab.svc.Metrics(lab.actor, api.NodeRef{ID: lab.binding.NodeID})
		if err != nil || m.Inspections.Baseline != nil {
			t.Fatal("group changed single-server baseline", err)
		}
		m.Settings.Enabled = true
		if _, err := lab.svc.MetricsSettings(lab.actor, m.Settings); err != nil {
			t.Fatal(err)
		}
	}
	v = call(a.actor, schedule, nil)
	call(a.actor, schedule, access.ErrConflict)
	w := work.NewWorker(a.bus)
	a.svc.RegisterMetrics(w)
	sweep := func() {
		t.Helper()
		job, err := w.Handlers[work.Route{Module: "ssh", Name: "group_tick"}](t.Context(), work.Job{})
		if err != nil {
			t.Fatal(err)
		}
		if err = a.db.Write(t.Context(), job); err != nil {
			t.Fatal(err)
		}
	}
	a.now = time.UnixMilli(v.NextAt)
	collect()
	sweep()
	v = call(reader, view, nil)
	if len(v.Reports) != 3 || !v.Reports[0].Scheduled || v.Reports[0].Version != 2 || v.Reports[0].Items[0].Sample == nil {
		t.Fatal("missing scheduled inspection", v)
	}
	request := api.SSHInspectionRequest{Action: "maintenance", GroupID: g.ID, GroupRevision: g.Revision,
		Reason: "group-window", StartsAt: a.now.UnixMilli(), EndsAt: a.now.Add(time.Hour).UnixMilli()}
	available, err := a.svc.MaintenanceWindows(a.actor)
	if err != nil || len(available) != 2 {
		t.Fatal("whole group", err)
	}
	for _, row := range available {
		request.Targets = append(request.Targets, api.SSHInspectionTarget{Target: row.Target, Revision: row.Revision})
	}
	incomplete := request
	incomplete.Targets = incomplete.Targets[:1]
	if _, err := a.svc.Inspection(a.actor, incomplete); !errors.Is(err, access.ErrConflict) {
		t.Fatal("partial group maintenance", err)
	}
	if _, err := a.svc.MaintenanceImpact(a.actor, request); err != nil {
		t.Fatal("group maintenance preview", err)
	}
	if _, err := a.svc.Inspection(a.actor, request); err != nil {
		t.Fatal("group maintenance", err)
	}
	visible, err := a.svc.MaintenanceWindows(limited)
	if err != nil || len(visible) != 1 || len(visible[0].Windows) != 1 || visible[0].Target != a.binding.SSHRef {
		t.Fatal("restricted group window", visible, err)
	}
	b.changeSecret(t, api.VaultChange{Action: "rotate"}, password)
	call(reader, view, access.ErrConflict)
	call(reader, export, access.ErrConflict)
	b.attach(t)
	call(reader, export, access.ErrConflict)
	v = call(reader, view, nil)
	if !v.Stale || v.NextAt != 0 || len(v.Baselines) != 0 || len(v.Reports) != 0 {
		t.Fatal("old binding inherited group data", v)
	}
	a.now = a.now.Add(2 * time.Minute)
	sweep()
	confirm.ExpectedVersion = 2
	call(a.actor, confirm, access.ErrConflict)
	g.Members = g.Members[:1]
	g = saveGroup(t, registry, a.actor, g)
	if _, err := a.svc.MaintenanceImpact(a.actor, request); !errors.Is(err, access.ErrConflict) {
		t.Fatal("changed maintenance scope", err)
	}
	call(a.actor, view, access.ErrConflict)
	call(reader, export, access.ErrConflict)
	export.GroupRevision = g.Revision
	call(reader, export, access.ErrConflict)
	view.GroupRevision = g.Revision
	if v = call(a.actor, view, nil); !v.Stale || len(v.Baselines) != 0 || len(v.Reports) != 0 {
		t.Fatal("membership inherited group data", v)
	}
}

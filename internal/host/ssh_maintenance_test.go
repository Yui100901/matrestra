package host

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	index "github.com/Yui100901/matrestra/internal/modules/catalog/app"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	ops "github.com/Yui100901/matrestra/internal/modules/ops/app"
	"github.com/Yui100901/matrestra/internal/modules/services"
	monitor "github.com/Yui100901/matrestra/internal/modules/services/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

func TestSSHMaintenanceAlternatives(t *testing.T) {
	addr, password, pin := systemHost(t, incidentFixture)
	a := setupSSHFeatures(t, addr, "operator", password, []module.Bundle{services.Bundle}, "ssh.collect", "services.read", "services.create", "services.probe", "services.manage")
	a.observe(t, pin)
	a.applySSH(t, api.SSHChange{Action: "trust", Identity: a.binding.Observed})
	addr, password, pin = systemHost(t, incidentFixture)
	b := registerSSH(t, a.roleLab, a.user, a.actor, addr, "operator", password, "备用机")
	b.observe(t, pin)
	b.applySSH(t, api.SSHChange{Action: "trust", Identity: b.binding.Observed})
	s := monitor.Service{Runtime: a.runtime(), Index: index.Index, Optional: map[string]monitor.Collector{
		"ssh": {Revision: a.svc.MonitorRevision, Collect: func(context.Context, access.Subject, api.ServiceAddress, func(context.Context, *sql.Tx) error) api.ServiceObservation {
			return api.ServiceObservation{Stage: "ssh", Quality: "good", Certificate: "none"}
		}},
	}}
	p := api.ServicePolicy{Name: "服务", Owner: "值班", Enabled: true, IntervalSeconds: 60, Failures: 1, Addresses: []api.ServiceAddress{
		{Label: "主机", Source: "ssh", Target: a.binding.NodeID, TimeoutMS: 1000},
		{Label: "备用位置", Source: "ssh", Target: b.binding.NodeID, TimeoutMS: 1000},
		{Label: "token=private", Source: "https", Target: "https://internal.invalid/private", ExpectedStatus: 200, TimeoutMS: 1000},
	}}
	ticket, err := s.Review(a.actor, api.ServiceReview{Policy: p})
	if err != nil {
		t.Fatal(err)
	}
	p, err = s.Apply(a.actor, api.ServiceApply{Policy: p, Token: ticket.Token})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Probe(a.actor, api.ServiceRef{ID: p.ID, Revision: p.Revision, AddressID: p.Addresses[1].ID}); err != nil {
		t.Fatal(err)
	}
	view := monitor.Service{Runtime: a.runtime(), Optional: map[string]monitor.Collector{"ssh": {Revision: a.svc.MaintenanceRevision}}}
	a.svc.MaintenanceOptions = view.MaintenanceOptions
	req := api.SSHInspectionRequest{Action: "maintenance", Targets: []api.SSHInspectionTarget{{Target: a.binding.SSHRef}}}
	check := func(actor context.Context, n int) []api.SSHMaintenanceMatch {
		t.Helper()
		v, err := a.svc.MaintenanceImpact(actor, req)
		if err != nil || len(v.Items) != len(req.Targets) || v.OpsChecked {
			t.Fatal("impact", err, v)
		}
		for _, item := range v.Items {
			if len(item.Alternatives) != n {
				t.Fatal("wrong visible locations", v)
			}
		}
		return v.Items
	}
	result := check(a.actor, 2)
	other := result[0].Alternatives[0]
	if other.Label != "备用位置" || other.Health != "healthy" || other.CheckedAt == 0 {
		t.Fatal("fresh observation", result)
	}
	raw, _ := json.Marshal(result)
	for _, hidden := range []string{"private", "internal.invalid", b.binding.NodeID, p.Addresses[1].ID} {
		if strings.Contains(string(raw), hidden) {
			t.Fatal("sensitive field leaked", hidden)
		}
	}
	a.now = a.now.Add(90*time.Second + time.Millisecond)
	if check(a.actor, 2)[0].Alternatives[0].Health != "unknown" {
		t.Fatal("stale observation displayed as fresh")
	}
	member, reader, _ := a.operator(t, "limited", "services.read")
	a.bind(t, member, a.create(t, "single-ssh", "nodes.read", "ssh.read", "ssh.manage", "ssh.collect"), nodes.Scope(api.Node{Kind: "server", ID: a.binding.NodeID}))
	if got := check(reader, 1)[0]; got.CanManage || got.Alternatives[0].Source != "https" {
		t.Fatal("revealed another server or granted management", got)
	}
	req.Targets = append(req.Targets, api.SSHInspectionTarget{Target: b.binding.SSHRef})
	if _, err = a.svc.MaintenanceImpact(reader, req); !errors.Is(err, access.ErrDenied) {
		t.Fatal("accepted hidden target", err)
	}
	if check(a.actor, 1)[0].Alternatives[0].Source != "https" {
		t.Fatal("another planned host counted as an alternative")
	}
	req.StartsAt, req.EndsAt = 100, 100
	if _, err = a.svc.MaintenanceImpact(a.actor, req); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("accepted empty interval", err)
	}
}

func TestSSHMaintenanceTasks(t *testing.T) {
	r := operations(t)
	d := sampleOps()
	d.Cron, d.Zone, d.Missed = "@every 60s", "UTC", "skip"
	d.Name = "token=private"
	plan := applyOps(t, r.svc, r.actor, api.OpsChange{Action: "save", Definition: d})
	run := applyOps(t, r.svc, r.actor, api.OpsChange{Action: "run", Definition: sampleOps()})
	selected := map[string]api.SSHRef{"a": {NodeID: "a", Revision: 1, NodeRevision: 1}}
	start := r.now.Add(10 * time.Minute).UnixMilli()
	tasks := func(actor context.Context, from, to int64) []api.SSHMaintenanceTask {
		t.Helper()
		var out []api.SSHMaintenanceTask
		err := r.svc.Run(actor, "ssh.maintenance_impact", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
			var err error
			out, err = r.svc.MaintenanceTasks(ctx, tx, a, selected, from, to)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	v := tasks(r.actor, start, start+1)
	if len(v) != 2 || v[0].ID != run.RunID || v[0].Status != "pending" || !slices.Equal(v[0].Servers, []string{"a"}) ||
		v[1].ID != plan.PlanID || v[1].WindowAt != start || v[1].At >= start || v[1].Name != "[已脱敏]" {
		t.Fatal("pending and recurring overlap", v)
	}
	if tasks(r.actor, start-1, start)[1].WindowAt != 0 {
		t.Fatal("end of window counted as an overlap")
	}
	_, other, _ := r.operator(t, "separate", "ops.read")
	if len(tasks(other, start, start+1)) != 0 {
		t.Fatal("revealed another member's plans")
	}
	selected["a"] = api.SSHRef{NodeID: "a", Revision: 2, NodeRevision: 1}
	if len(tasks(r.actor, start, start+1)) != 0 {
		t.Fatal("old task followed changed SSH binding")
	}
	selected["a"] = api.SSHRef{NodeID: "a", Revision: 1, NodeRevision: 1}
	invoke := r.svc.Invoke
	var during []api.SSHMaintenanceTask
	r.svc.Invoke = func(ctx context.Context, call ops.Call, guard ops.Guard) (api.OpsResult, error) {
		err := r.svc.Run(r.actor, "ssh.maintenance_impact", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
			var err error
			during, err = r.svc.MaintenanceTasks(ctx, tx, a, selected, start, start+1)
			return err
		})
		if err != nil {
			return api.OpsResult{}, err
		}
		return invoke(ctx, call, guard)
	}
	r.cycle(t, run.RunID)
	if len(during) != 2 || during[0].Status != "inflight" || len(tasks(r.actor, start, start+1)) != 1 {
		t.Fatal("expected a running target only until it completed", during)
	}
	me, err := r.s.Me(r.actor)
	if err != nil {
		t.Fatal(err)
	}
	if err = r.s.Withdraw(r.admin, withdraw(r.binding)); err != nil {
		t.Fatal(err)
	}
	r.bind(t, me.Member, r.create(t, "single-task", "ops.read"), nodes.Scope(api.Node{Kind: "server", ID: "a"}))
	if len(tasks(r.actor, start, start+1)) != 0 {
		t.Fatal("whole plan not visible")
	}
}

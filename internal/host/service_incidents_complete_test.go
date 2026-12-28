//go:build complete

package host

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	monitor "github.com/Yui100901/matrestra/internal/modules/services/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func assertIncidentSource(t *testing.T, rt access.Runtime, ctx context.Context, source monitor.IncidentSource, id string, want error) api.ServiceIncidentActivity {
	t.Helper()
	var v api.ServiceIncidentActivity
	err := rt.Run(ctx, "services.incident_lookup", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		v, err = source.Lookup(ctx, tx, a, id)
		return err
	})
	if !errors.Is(err, want) {
		t.Fatal("lookup", err, want)
	}
	if err != nil && (v.ID != "" || v.Name != "") {
		t.Fatal("unauthorized metadata", v)
	}
	b, _ := json.Marshal(v)
	for _, secret := range []string{"SHA256:", "/srv/", "credential", "token=", "uptime", "隔离构建日志", "rollover"} {
		if strings.Contains(string(b), secret) {
			t.Fatal("private task metadata")
		}
	}
	return v
}

func incidentNearby(t *testing.T, rt access.Runtime, ctx context.Context, source monitor.IncidentSource, addr api.ServiceAddress, host bool) []api.ServiceIncidentActivity {
	t.Helper()
	var out []api.ServiceIncidentActivity
	err := rt.Run(ctx, "services.incident_nearby", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		at := rt.Bus.Now().UnixMilli()
		out, err = source.Nearby(ctx, tx, a, addr, host, at-60000, at+1)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestServiceIncidentOpsEvidence(t *testing.T) {
	h := operations(t)
	rt := h.runtime()
	me, err := h.s.Me(h.actor)
	if err != nil {
		t.Fatal(err)
	}
	h.bind(t, me.Member, h.create(t, "机器列表", "nodes.read"), domain.Whole)
	_, reader, _ := h.operator(t, "other", "ops.read", "ssh.read", "nodes.read")
	d := sampleOps()
	d.Nodes, d.Batches = []string{"a", "b"}, []int{2}
	id := applyOps(t, h.svc, h.actor, api.OpsChange{Action: "run", Definition: d}).RunID
	h.cycle(t, id)
	source := monitor.IncidentSource{Lookup: h.svc.IncidentActivity, Nearby: h.svc.IncidentChanges}
	v := assertIncidentSource(t, rt, h.actor, source, id, nil)
	if v.Name != d.Name || v.Kind != "command" || v.Status != "success" || v.FinishedAt == 0 {
		t.Fatal(v)
	}
	assertIncidentSource(t, rt, reader, source, id, access.ErrDenied)
	addr := api.ServiceAddress{Source: "ssh", Target: "a", SourceRevision: 1}
	if rows := incidentNearby(t, rt, h.actor, source, addr, true); len(rows) != 1 || rows[0].ID != id || rows[0].Relation != "host" {
		t.Fatal(rows)
	}
	if rows := incidentNearby(t, rt, h.actor, source, addr, false); len(rows) != 0 {
		t.Fatal(rows)
	}
	addr.SourceRevision++
	if rows := incidentNearby(t, rt, h.actor, source, addr, true); len(rows) != 0 {
		t.Fatal("stale binding", rows)
	}

	_, auditor, _ := h.operator(t, "auditor", "nodes.read", "ssh.read", "ssh.collect", "platform.audit")
	if err := rt.Run(h.actor, "ssh.services.control", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if err := rt.Audit(ctx, tx, a, "ssh.services.stop.requested", "b"); err != nil {
			return err
		}
		if err := rt.Audit(ctx, tx, a, "ssh.services.restart.requested", "a"); err != nil {
			return err
		}
		return rt.Audit(ctx, tx, a, "ssh.monitor", "a")
	}); err != nil {
		t.Fatal(err)
	}
	addr.SourceRevision = 1
	requests := systemdIncidentSource(rt)
	if rows := incidentNearby(t, rt, auditor, requests, addr, true); len(rows) != 1 || rows[0].Status != "requested" ||
		len(rows[0].Evidence) != 1 || rows[0].Evidence[0].Action != "ssh.services.restart.requested" {
		t.Fatal(rows)
	}
	if rows := incidentNearby(t, rt, h.actor, requests, addr, true); len(rows) > 0 {
		t.Fatal("audit without grant")
	}
	if rows := incidentNearby(t, rt, auditor, requests, addr, false); len(rows) > 0 {
		t.Fatal("unsolicited host data")
	}
}

func TestServiceIncidentWorkflowEvidence(t *testing.T) {
	h := featureFixture(t, engine.Bundle)
	ctx, grant := runner(t, h)
	s := graphService(t, h)
	ref := publishGraph(t, s, ctx, graphExample())
	run, err := s.Start(ctx, api.StartGraph{GraphRef: ref, Entry: "start", Key: "incident", Inputs: []api.GraphValue{{Name: "n", Value: "0"}}})
	if err != nil {
		t.Fatal(err)
	}
	p := featurePorts{}
	cases := monitor.NewIncidents(h.runtime())
	p.attachIncidentProjects(cases)
	source := cases.Sources["engine"]
	assertIncidentSource(t, h.runtime(), ctx, source, run.ID, access.ErrDenied)
	p.engine = s
	v := assertIncidentSource(t, h.runtime(), ctx, source, run.ID, nil)
	if v.Object != ref.ID || v.Status != "success" || v.Origin != "MANUAL" || v.FinishedAt == 0 {
		t.Fatal(v)
	}
	if err = h.s.Withdraw(h.admin, withdraw(grant)); err != nil {
		t.Fatal(err)
	}
	assertIncidentSource(t, h.runtime(), ctx, source, run.ID, access.ErrDenied)
}

func TestServiceIncidentDeliveryEvidence(t *testing.T) {
	h := newTransfers(t, "test", "delivery.build")
	rt := h.runtime()
	project := h.target.ProjectID
	address := api.ServiceAddress{Source: "https", Target: "https://app.example.test/health"}
	_, err := h.svc.ApplyProjectService(h.actor, api.ProjectServiceChange{ProjectService: api.ProjectService{
		ProjectID: project, Service: h.target.Service, Name: "网关", Addresses: []api.ProjectServiceAddress{{Name: "入口", URL: address.Target}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	ref := h.enqueue(t)
	h.worker.Cycle(t.Context())
	h.builderBookmark(t)
	p := featurePorts{delivery: h.svc}
	cases := monitor.NewIncidents(rt)
	p.attachIncidentProjects(cases)
	source := cases.Sources["deployment"]
	v := assertIncidentSource(t, rt, h.actor, source, ref.ID, nil)
	if v.Object != project || v.Status != "success" || v.FinishedAt == 0 {
		t.Fatal(v)
	}
	if rows := incidentNearby(t, rt, h.actor, source, address, false); len(rows) != 1 || rows[0].ID != ref.ID || rows[0].Relation != "address" {
		t.Fatal(rows)
	}
	other := address
	other.Target += "/other"
	if rows := incidentNearby(t, rt, h.actor, source, other, false); len(rows) != 0 {
		t.Fatal("partial URL", rows)
	}
	build := cases.Sources["build"]
	v = assertIncidentSource(t, rt, h.actor, build, "saved-build", nil)
	if v.Kind != "build" || v.Object != project || !strings.Contains(v.Name, "编译服务") {
		t.Fatal(v)
	}
	h.svc.Use = func(context.Context, *sql.Tx, access.Subject, api.ProjectUse) error { return access.ErrDenied }
	if rows := incidentNearby(t, rt, h.actor, source, address, false); len(rows) > 0 {
		t.Fatal("lost machine grant", rows)
	}
	assertIncidentSource(t, rt, h.actor, source, ref.ID, access.ErrDenied)
	assertIncidentSource(t, rt, h.actor, build, "saved-build", access.ErrDenied)
}

func TestServiceIncidentContainerEvidence(t *testing.T) {
	h := newContainerLab(t, "test")
	rt := h.roleLab.runtime()
	enableRestartFixture(t, h)
	in := api.ContainerPreview{Target: h.source, ContainerID: strings.Repeat("c", 64), Kind: "restart", Reason: "rollover"}
	preview, err := h.service.Preview(h.actor, in)
	if err != nil {
		t.Fatal(err)
	}
	p := featurePorts{containers: h.service}
	cases := monitor.NewIncidents(rt)
	p.attachIncidentProjects(cases)
	source := cases.Sources["containers"]
	assertIncidentSource(t, rt, h.actor, source, preview.ID, access.ErrDenied)
	id := h.apply(t, preview, h.actor, "execute").ID
	h.worker.Cycle(t.Context())
	v := assertIncidentSource(t, rt, h.actor, source, id, nil)
	if v.Object != h.source.ProjectID || v.Kind != "container.restart" || v.Status != "success" {
		t.Fatal(v)
	}
	assertIncidentSource(t, rt, h.reviewer, source, id, access.ErrDenied)
}

func TestServiceIncidentExternalEvidence(t *testing.T) {
	h := newTransfers(t, "test")
	rt := h.runtime()
	addr := api.ServiceAddress{Source: "https", Target: "https://status.example.test/health"}
	_, err := h.svc.ApplyProjectService(h.actor, api.ProjectServiceChange{ProjectService: api.ProjectService{
		ProjectID: h.target.ProjectID, Service: h.target.Service, Name: "门户", Addresses: []api.ProjectServiceAddress{{Name: "入口", URL: addr.Target}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	at := h.now.UnixMilli()
	if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO delivery_external_jobs
 (id,space_id,project_id,service,name,cron,zone,grace,revision,enabled,actor,next_due,wake_at)
 VALUES ('daily',?,?,?,'每日检查','0 0 * * *','UTC',30,1,1,x'7b7d',0,0)`, h.space, h.target.ProjectID, h.target.Service); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO delivery_external_cycles(job_id,due,deadline,state,abnormal_at,recovered_at) VALUES ('daily',?,?, 'recovered',?,?)`, at-120000, at-60000, at-60000, at)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	p := featurePorts{delivery: h.svc}
	cases := monitor.NewIncidents(rt)
	p.attachIncidentProjects(cases)
	source := cases.Sources["external"]
	if source.Lookup != nil {
		t.Fatal("receipt is not a linkable task")
	}
	if rows := incidentNearby(t, rt, h.actor, source, addr, false); len(rows) != 1 || rows[0].Relation != "address" || rows[0].Status != "recovered" || rows[0].Service != h.target.Service {
		t.Fatal(rows)
	}
	if rows := incidentNearby(t, rt, h.admin, source, addr, false); len(rows) != 0 {
		t.Fatal("project permission", rows)
	}
	addr.Target += "/unrelated"
	if rows := incidentNearby(t, rt, h.actor, source, addr, false); len(rows) != 0 {
		t.Fatal("partial URL", rows)
	}
}

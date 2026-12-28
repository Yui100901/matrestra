package host

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/Yui100901/matrestra/api"
	index "github.com/Yui100901/matrestra/internal/modules/catalog/app"
	"github.com/Yui100901/matrestra/internal/modules/services"
	monitor "github.com/Yui100901/matrestra/internal/modules/services/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

func incidentFixture(ch ssh.NewChannel) {
	stream, reqs, err := ch.Accept()
	if err != nil {
		return
	}
	defer stream.Close()
	req := <-reqs
	var exec struct{ Command string }
	if req == nil || req.Type != "exec" || ssh.Unmarshal(req.Payload, &exec) != nil ||
		!strings.Contains(exec.Command, "echo matrestra-incident-v1") || strings.Contains(exec.Command, "/srv/ops") {
		return
	}
	if req.Reply(true, nil) != nil {
		return
	}
	_, _ = io.WriteString(stream, "matrestra-incident-v1\n")
	input, err := io.ReadAll(io.LimitReader(stream, 4096))
	if err != nil {
		return
	}
	switch string(input) {
	case "[]\n":
		_, _ = io.WriteString(stream, "{\"intervalMs\":713,\"cpu\":[{\"pid\":10,\"name\":\"app\",\"rss\":16,\"cpu\":32.25}],\"memory\":[],\"ports\":[],\"notes\":[]}\n")
	case "[\"/srv/ops\"]\n":
		_, _ = io.WriteString(stream, "[{\"bytes\":2010,\"mount\":\"/srv\",\"complete\":true,\"root\":\"/etc/other\"}]\n")
	default:
		return
	}
	_, _ = stream.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
}

// The fixture accepts only the fixed Linux measurement command. Each host
// has a distinct kernel so a group baseline can be checked independently.
func historyFixture(kernel string) func(ssh.NewChannel) {
	return func(ch ssh.NewChannel) {
		stream, reqs, err := ch.Accept()
		if err != nil {
			return
		}
		defer stream.Close()
		req := <-reqs
		var exec struct{ Command string }
		if req == nil || req.Type != "exec" || ssh.Unmarshal(req.Payload, &exec) != nil ||
			!strings.HasPrefix(exec.Command, "# matrestra-linux-info-v1\n") || req.Reply(true, nil) != nil {
			return
		}
		_, _ = io.WriteString(stream, `linux
kernel `+kernel+`
arch arm64
system Example OS
net_before 40 eth0 9007199254740993 1024
net_after 41 eth0 9007199254741121 4096
net_before 40 lo 100 100
net_after 41 lo 100 100
boot 9d629f29-86e1-4d66-a42c-ed730a1e8546
mount_id 1 8:1 /
mount_id 2 8:2 /srv
SwapTotal: 1024
SwapFree: 768
mounts
dev 100 10 90 10% /
dev 200 120 80 60% /srv
`)
		_, _ = stream.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
	}
}

func TestSSHInspectionHistory(t *testing.T) {
	addr, password, pin := systemHost(t, historyFixture("6.8"))
	a := setupSSHFeatures(t, addr, "operator", password, nil, "ssh.collect")
	a.observe(t, pin)
	a.applySSH(t, api.SSHChange{Action: "trust", Identity: a.binding.Observed})
	a.probe(t, "connected")
	addr, password, pin = systemHost(t, historyFixture("5.5"))
	b := registerSSH(t, a.roleLab, a.user, a.actor, addr, "operator", password, "对照机")
	b.observe(t, pin)
	b.applySSH(t, api.SSHChange{Action: "trust", Identity: b.binding.Observed})
	b.probe(t, "connected")

	request := api.SSHInspectionRequest{Action: "record"}
	for _, lab := range []*sshLab{a, b} {
		ref := lab.binding.SSHRef
		c, err := lab.svc.Collect(lab.actor, ref)
		if err != nil || c.Status != "partial" {
			t.Fatal("fixed sample", c, err)
		}
		request.Targets = append(request.Targets, api.SSHInspectionTarget{Target: ref, AttemptedAt: c.AttemptedAt})
	}
	report, err := a.svc.Inspection(a.actor, request)
	if err != nil || report.Count != 2 {
		t.Fatal("group report", report, err)
	}
	request.Action, request.ReferenceID, request.Fields = "baseline", b.binding.NodeID, []string{"kernel"}
	for i := range request.Targets {
		request.Targets[i].SnapshotID, request.Targets[i].Revision = report.ID, 1
	}
	if _, err := a.svc.Inspection(a.actor, request); err != nil {
		t.Fatal("reference should be resolved before its targets", err)
	}
	state, err := a.svc.Metrics(a.actor, api.NodeRef{ID: a.binding.NodeID})
	if err != nil || state.Inspections.Baseline == nil || state.Inspections.Baseline.Sample.Kernel != "5.5" ||
		state.Inspections.Baseline.Sample.System != "" || len(state.Inspections.Baseline.Sample.Disks) != 0 ||
		state.Inspections.History[0].Sample.Kernel != "6.8" || state.Inspections.History[0].Baseline != nil {
		t.Fatal("expected only selected facts from reference, with immutable history", state.Inspections, err)
	}
	a.now = a.now.Add(time.Minute)
	if _, err := a.svc.Collect(a.actor, a.binding.SSHRef); err != nil {
		t.Fatal(err)
	}
	h := api.SSHHistoryRequest{Target: a.binding.SSHRef, Hours: 24, Mount: "/"}
	v, err := a.svc.History(a.actor, h)
	if err != nil || len(v.Points) != 2 || v.Interface != "eth0" || v.RXBytes != "9007199254741121" || v.TXBytes != "4096" ||
		v.SwapFree == nil || *v.SwapFree != 768*1024 || len(v.Mounts) != 2 || len(v.Interfaces) != 2 {
		t.Fatal("history", v, err)
	}
	row := v.Points[1]
	if !row.Continuous || row.Disk == nil || row.Usage == nil || *row.Usage.Disk != 10 || *row.RX != 128 || *row.TX != 3072 {
		t.Fatal("selected disk, network or continuity", row)
	}
	h.Mount, h.Interface = "/gone", "eth1"
	v, err = a.svc.History(a.actor, h)
	if err != nil || len(v.Points) != 2 || v.Points[0].Usage.Disk != nil || v.Points[0].RX != nil || v.Points[1].Continuous {
		t.Fatal("missing resources were replaced by unrelated values", v, err)
	}
	h.Hours = 168
	if _, err := a.svc.History(a.actor, h); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("unbounded history request", err)
	}
	h.Hours = 1
	h.Target.Revision++
	if _, err := a.svc.History(a.actor, h); !errors.Is(err, access.ErrConflict) {
		t.Fatal("accepted wrong binding", err)
	}
	// Populate the same persisted table as a 30-second schedule. Deliberately
	// include one point just outside the day, and retain the two live probes.
	h = api.SSHHistoryRequest{Target: a.binding.SSHRef, Hours: 24}
	err = a.svc.Run(a.actor, "ssh.history", "", func(ctx context.Context, tx *sql.Tx, actor access.Subject) error {
		_, err := tx.ExecContext(ctx, `WITH RECURSIVE times(at,count) AS
 (VALUES(?,1) UNION ALL SELECT at-30000,count+1 FROM times WHERE count<2881)
 INSERT INTO ssh_metric_samples(space_id,node_id,revision,observed_at,sample)
 SELECT ?,?,0,at,CAST(json_object('at',at,'status','timeout') AS BLOB) FROM times`,
			a.bus.Now().UnixMilli()-30000, actor.Space, h.Target.NodeID)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	v, err = a.svc.History(a.actor, h)
	if err != nil || len(v.Points) != 2882 || v.Points[0].At != a.bus.Now().Add(-24*time.Hour).UnixMilli() ||
		v.Points[0].Usage != nil || v.LimitReached {
		t.Fatal("24h range truncated or stale reading reused", len(v.Points), err)
	}
	h.Hours = 0
	if v, err := a.svc.History(a.actor, h); err != nil || len(v.Points) != 288 {
		t.Fatal("compact history", len(v.Points), err)
	}
}

func TestSSHInspectionMaintenance(t *testing.T) {
	addr, password, pin := systemHost(t, incidentFixture)
	lab := setupSSHFeatures(t, addr, "operator", password, []module.Bundle{services.Bundle}, "ssh.use", "ssh.collect", "services.create", "services.read", "services.manage", "services.probe")
	lab.observe(t, pin)
	lab.applySSH(t, api.SSHChange{Action: "trust", Identity: lab.binding.Observed})
	lab.probe(t, "connected")
	id := lab.binding.NodeID
	ref := lab.binding.SSHRef
	if _, err := lab.svc.MountUsage(lab.actor, ref); !errors.Is(err, access.ErrDenied) {
		t.Fatal("unguarded directory measurement", err)
	}
	lab.svc.OpsRoot = func(context.Context, *sql.Tx, access.Subject, string) (string, error) { return "/srv/ops", nil }
	dirs, err := lab.svc.MountUsage(lab.actor, ref)
	if err != nil || len(dirs.Directories) != 1 || dirs.Directories[0].Root != "/srv/ops" || dirs.Directories[0].Bytes != 2010 {
		t.Fatal("directory measurement", dirs, err)
	}
	snap, err := lab.svc.Incident(lab.actor, ref)
	if err != nil || snap.Status != "ready" || len(snap.CPU) != 1 || snap.CPU[0].CPU != 32.25 {
		t.Fatal("snapshot", snap, err)
	}
	_, reader, _ := lab.operator(t, "observer", "nodes.read", "ssh.read", "ssh.collect")
	if _, err = lab.svc.Incident(reader, ref); !errors.Is(err, access.ErrDenied) {
		t.Fatal("snapshot without SSH use", err)
	}
	if data, err := lab.svc.Metrics(reader, api.NodeRef{ID: id}); err != nil || len(data.Inspections.Incidents) != 0 || data.Inspections.CanInspect {
		t.Fatal("snapshot visible to reader", err)
	}
	data, err := lab.svc.Metrics(lab.actor, api.NodeRef{ID: id})
	if err != nil || !data.Inspections.CanInspect || len(data.Inspections.Incidents) != 1 || data.Inspections.Incidents[0].ID != snap.ID {
		t.Fatal("missing snapshot", err)
	}
	var notices []api.ServiceEvent
	s := monitor.Service{Runtime: lab.runtime(), Index: index.Index, ServerMuted: lab.svc.ServiceMuted,
		Notify: func(_ context.Context, _ *sql.Tx, _, _ string, e api.ServiceEvent) error {
			notices = append(notices, e)
			return nil
		},
		Optional: map[string]monitor.Collector{"ssh": {
			Revision: lab.svc.MonitorRevision,
			Collect: func(context.Context, access.Subject, api.ServiceAddress, func(context.Context, *sql.Tx) error) api.ServiceObservation {
				return api.ServiceObservation{Stage: "ssh", Quality: "bad", Certificate: "none", Cause: "unreachable"}
			},
		}},
	}
	lab.svc.MaintenanceTarget, lab.svc.MaintenanceOptions = s.MaintenanceTarget, s.MaintenanceOptions
	p, err := s.Apply(lab.actor, api.ServiceApply{Policy: api.ServicePolicy{Name: "主机监测", Owner: "值班", IntervalSeconds: 60, Failures: 1, Addresses: []api.ServiceAddress{
		{Source: "ssh", Label: "主机", Target: id, TimeoutMS: 1000},
	}}})
	if err != nil {
		t.Fatal("service", err)
	}
	now := lab.bus.Now().UnixMilli()
	req := api.SSHInspectionRequest{Action: "maintenance", StartsAt: now - 100, EndsAt: now + time.Hour.Milliseconds(), Reason: "升级", Targets: []api.SSHInspectionTarget{{Target: ref, Revision: data.Inspections.Revision}}}
	impact, err := lab.svc.MaintenanceImpact(lab.actor, req)
	if err != nil || len(impact.Items) != 1 || !impact.Items[0].CanManage || impact.Items[0].Target.ID != p.ID {
		t.Fatal("impact", impact, err)
	}
	match := impact.Items[0].Target
	forged := match
	forged.AddressID = "elsewhere"
	req.Targets[0].Services = []api.ServiceRef{forged}
	if _, err = lab.svc.Inspection(lab.actor, req); !errors.Is(err, access.ErrConflict) {
		t.Fatal("accepted other address", err)
	}
	req.Targets[0].Services = []api.ServiceRef{match}
	if _, err = lab.svc.Inspection(lab.actor, req); err != nil {
		t.Fatal("maintenance", err)
	}
	verify := func(want bool) {
		t.Helper()
		err := lab.svc.Run(lab.actor, "ssh.metrics", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
			muted := func(m api.ServiceRef, at int64) bool {
				return lab.svc.ServiceMuted(ctx, tx, a.Space, m, p.Addresses[0], at)
			}
			stale := match
			stale.Revision++
			if muted(match, now) != want || muted(stale, now) || muted(forged, now) || muted(match, req.EndsAt) {
				return errors.New("muted unexpected address or window")
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	verify(true)
	if _, err := lab.svc.MaintenanceImpact(lab.actor, req); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale preview", err)
	}
	muted, err := s.Probe(lab.actor, match)
	if err != nil || len(muted.Incidents) != 1 || muted.Incidents[0].State != "muted" || len(notices) != 0 ||
		len(muted.Events) != 1 || !muted.Events[0].Muted || muted.Policy.WindowEnd != 0 {
		t.Fatal("probe should still run and record a muted incident", muted, notices, err)
	}
	req.Targets[0].Services = nil
	req.Targets[0].Revision++
	req.Action = "end"
	if _, err = lab.svc.Inspection(lab.actor, req); err != nil {
		t.Fatal("end", err)
	}
	verify(false)
	resumed, err := s.Probe(lab.actor, match)
	if err != nil || len(resumed.Incidents) != 1 || resumed.Incidents[0].State != "open" ||
		len(notices) != 1 || notices[0].Muted || notices[0].Kind != "open" || resumed.Incidents[0].Count != 2 {
		t.Fatal("failure should notify once on the first probe after maintenance", resumed, notices, err)
	}
	req.Action = "maintenance"
	req.Targets[0].Revision++
	if _, err = lab.svc.Inspection(lab.actor, req); err != nil {
		t.Fatal("another maintenance", err)
	}
	verify(false)
	data, err = lab.svc.Metrics(lab.actor, api.NodeRef{ID: id})
	windows := data.Inspections.Windows
	if err != nil || len(windows) != 1 || windows[0].EndedAt == 0 || windows[0].ServiceCount != 1 {
		t.Fatal("missing history", windows, err)
	}
	req.Targets[0].Revision = data.Inspections.Revision
	req.Targets[0].Services = []api.ServiceRef{match}
	if _, err = lab.svc.Inspection(lab.actor, req); !errors.Is(err, access.ErrConflict) {
		t.Fatal("overlap without explicit confirmation", err)
	}
	req.AllowOverlap = true
	first, err := lab.svc.Inspection(lab.actor, req)
	if err != nil {
		t.Fatal("confirmed overlap", err)
	}
	req.Targets[0].Revision++
	second, err := lab.svc.Inspection(lab.actor, req)
	if err != nil {
		t.Fatal("second overlapping silence", err)
	}
	verify(true)
	entries, err := lab.svc.MaintenanceWindows(reader)
	if err != nil || len(entries) != 1 || len(entries[0].Windows) != 4 || entries[0].CanManage ||
		entries[0].Windows[0].ID != second.ID || entries[0].Windows[1].ID != first.ID {
		t.Fatal("read-only window list", entries, err)
	}
	_, hidden, _ := lab.operator(t, "windowsreader", "nodes.read", "ssh.read")
	if entries, err := lab.svc.MaintenanceWindows(hidden); err != nil || len(entries) != 0 {
		t.Fatal("windows visible without resource grant", entries, err)
	}
	req.Action, req.AllowOverlap = "end", false
	req.Targets[0].Revision++
	req.Targets[0].Services = nil
	req.Targets[0].WindowID = first.ID
	if _, err = lab.svc.Inspection(reader, req); !errors.Is(err, access.ErrDenied) {
		t.Fatal("read-only end permitted", err)
	}
	if _, err = lab.svc.Inspection(lab.actor, req); err != nil {
		t.Fatal("end older window", err)
	}
	verify(true)
	req.Targets[0].Revision++
	req.Targets[0].WindowID = second.ID
	if _, err = lab.svc.Inspection(lab.actor, req); err != nil {
		t.Fatal("end newer window", err)
	}
	verify(false)
	cfg := lab.config
	cfg.User = "newuser"
	lab.applySSH(t, api.SSHChange{Action: "configure", Config: cfg})
	entries, err = lab.svc.MaintenanceWindows(reader)
	if err != nil || len(entries) != 1 || len(entries[0].Windows) != 0 {
		t.Fatal("window followed a replacement identity", entries, err)
	}
}

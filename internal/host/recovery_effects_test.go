//go:build complete

package host

import (
	"context"
	"errors"
	"io"
	"os"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/actions"
	"github.com/Yui100901/matrestra/internal/modules/delivery"
	ship "github.com/Yui100901/matrestra/internal/modules/delivery/app"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	relay "github.com/Yui100901/matrestra/internal/modules/delivery/runner"
	"github.com/Yui100901/matrestra/internal/modules/engine"
	graphs "github.com/Yui100901/matrestra/internal/modules/engine/app"
	"github.com/Yui100901/matrestra/internal/modules/https"
	"github.com/Yui100901/matrestra/internal/modules/projects"
	projectapp "github.com/Yui100901/matrestra/internal/modules/projects/app"
	sshmod "github.com/Yui100901/matrestra/internal/modules/ssh"
	"github.com/Yui100901/matrestra/internal/modules/vault"
	sshexec "github.com/Yui100901/matrestra/internal/platform/remote"
	"github.com/Yui100901/matrestra/internal/platform/work"
	"github.com/Yui100901/matrestra/protocol/device"
)

// Exercise the production graph policy with the in-memory transfer fixture.
// No SSH server or actual production host is contacted.
func recoveryDeployment(t *testing.T, h *licenseLab) *transferLab {
	t.Helper()
	_, manager, _ := h.operator(t, "projectmanager", "projects.read", "projects.manage", "projects.create", "projects.link", "catalog.read")
	p := &projectLab{roleLab: h.roleLab, ctx: manager, service: projectService(h.runtime())}
	id := p.changeProject(t, api.ProjectChange{Action: "create", Name: "恢复演练"}).ID
	member, actor, _ := h.operator(t, "integrator", "delivery.read", "delivery.artifacts", "delivery.targets", "delivery.deploy", "delivery.reconcile", "delivery.execute",
		"engine.create", "engine.read", "engine.edit", "engine.publish", "engine.run", "projects.read", "projects.manage", "projects.automate", "ssh.use", "ssh.read", "catalog.read", "nodes.read", "vault.use")
	d := &deliveryLab{projectLab: p, svc: &ship.Service{Runtime: h.runtime(), Project: projectapp.Workspace}, user: member, actor: actor, set: api.RepoSet{ProjectID: id}}
	return prepareTransfers(t, d, "production")
}

func recoveryGraph(t *testing.T, d *transferLab) *graphs.Service {
	t.Helper()
	g := graphService(t, d.roleLab)
	g.CheckProject = d.service.CheckGraphProject
	d.svc.Graph = g
	if err := g.Install(graphs.Provider{Spec: domain.Deploy(), Handler: deployStep{d.svc}}); err != nil {
		t.Fatal(err)
	}
	g.Register(d.worker)
	d.worker.OnError = func(err error) { t.Error(err) }
	return g
}

func TestRecoverySnapshotInFlightEffects(t *testing.T) {
	h := licenseFixture(t, https.Bundle, actions.Bundle, projects.Bundle, vault.Bundle, sshmod.Bundle, engine.Bundle, delivery.Bundle)
	h.wireClock()
	ctx := t.Context()
	inv := nodeService(h.roleLab)
	def := sensorDefinition()
	def.Schema.Actions[1].Access = "licensed"
	ty, err := inv.Publish(h.manager, api.PublishNodeType{Definition: def})
	if err != nil {
		t.Fatal(err)
	}
	h.node = addNode(t, inv, h.manager, ty, "授权灯具")
	policy := append(sampleFeatures(), api.ProductFeature{Key: "action.dim", Label: "调光", Capability: ty.Version, Access: "licensed", Entitlement: "pro", SeatMode: "seat"})
	h.productA = h.submit(t, h.productA, api.ProductChange{Action: "policy", Features: policy})
	send, _, _, stop := startChannel(t, h.roleLab)
	key := h.writeLicense(t, h.issueChange(1)).Keys[0]
	dev := h.online(t, func(ctx context.Context, p []byte) (device.Response, error) { return send(ctx, p) }, "演练终端", key)
	if _, err := dev.pulse(ctx, false); err != nil {
		t.Fatal(err)
	}
	paid := h.alter(t, h.seats(t, key.ID, 1).License, "renew", 600)
	pending := h.command(t, h.seller, changeLicense(paid, "renew", 120))
	_, operator, _ := h.operator(t, "lighting", "actions.read", "actions.run", "actions.reconcile")
	s := controls(t, h.roleLab)
	op := submitAction(t, s, operator, dim(dev.device.h.node))
	cmd, err := dev.PullAction(ctx)
	if err != nil || cmd == nil || cmd.OperationID != op.ID {
		t.Fatal("dispatch", err)
	}
	if _, err = dev.ReceiveAction(ctx, cmd.ActionRef); err != nil {
		t.Fatal(err)
	}

	d := recoveryDeployment(t, h)
	g := recoveryGraph(t, d)
	log := "artifact=" + d.file.ID + " operation=" + op.ID + "\n"
	if err := h.db.PublishFile("drill", "release.log", func(f *os.File) error { _, err := io.WriteString(f, log); return err }); err != nil {
		t.Fatal(err)
	}
	// Snapshot after the fixture switched its slot but before the service
	// committed that receipt. The original then records both outcomes.
	var restore func() *lab
	d.svc.Transfer = func(session sshexec.Session, req relay.Transfer) (relay.Receipt, error) {
		receipt, err := d.remote(session, req)
		if req.Action == "activate" && err == nil && restore == nil {
			restore = recoverySnapshot(t, h.lab)
		}
		return receipt, err
	}
	b := &buildLab{deliveryLab: d.deliveryLab, graph: g, worker: d.worker, space: d.space}
	detail := b.run(t, deploymentChain(d.target), api.GraphValue{Name: "file", Value: d.file.ID})
	if restore == nil || detail.Run.Status != "success" || d.sends != 1 || d.switches != 1 || d.state.Slot == "" || d.state.Digest == "" {
		t.Fatal("missing activation", detail.Run.Status, d.sends, d.switches)
	}
	expected := d.state
	if result, err := dev.ReportResult(ctx, success(cmd)); err != nil || result.State != "succeeded" {
		t.Fatal("original receipt", err)
	}
	stop()
	r := restore()
	report, err := r.bus.Report(ctx)
	if err != nil || len(report.Pending) != 1 || report.Pending[0].Kind != "job" || report.Pending[0].State != "leased" {
		t.Fatal("in-flight job", report.Pending, err)
	}
	if err := r.bus.Resume(ctx, report.Instance); !errors.Is(err, work.ErrReview) {
		t.Fatal("job bypass", err)
	}
	// The independently retained slot, digest and completed original run
	// identify this job, but a job decision alone is not a module receipt.
	var job string
	if err := r.db.Read().QueryRowContext(ctx, "SELECT job FROM delivery_deployments WHERE id=?", expected.Slot).Scan(&job); err != nil || job != report.Pending[0].ID {
		t.Fatal("wrong job", err)
	}
	if err := r.bus.Reconcile(ctx, report.Pending[0], true); err != nil {
		t.Fatal(err)
	}
	resumeRecovered(t, r)
	attachRecovered(t, h.roleLab, r)
	h.wireClock()
	h.attach()
	h.attachLicense(t)
	h.seller = mustLogin(t, h.s, "east", "issuer", operatorProof().Password)
	operator = mustLogin(t, h.s, "east", "lighting", operatorProof().Password)
	d.actor = mustLogin(t, h.s, "east", "integrator", operatorProof().Password)
	if found := h.seats(t, key.ID, 0); found.License.ExpiresAt != paid.ExpiresAt || found.License.State != "revoked" {
		t.Fatal("restored entitlement")
	}
	if _, err := h.licensing.Apply(h.seller, pending); err == nil {
		t.Fatal("stale renewal proof")
	}
	send, _, _, stop = startChannel(t, h.roleLab)
	_, err = dev.ReportResult(ctx, success(cmd))
	expectRejection(t, err, device.Denied)
	stop()
	s = controls(t, h.roleLab)
	d.service = projectService(h.runtime())
	d.svc.Runtime = h.runtime()
	d.worker = work.NewWorker(r.bus)
	d.svc.Register(d.worker)
	s.Register(d.worker)
	g = recoveryGraph(t, d)
	d.svc.Transfer = d.remote
	for range 3 {
		d.worker.Cycle(ctx)
	}
	if d.sends != 1 || d.switches != 1 || d.state != expected {
		t.Fatal("repeated production write")
	}
	checkRecoveredAction(t, h.roleLab, operator, op)
	checkRecoveredDeployment(t, d, g, detail, expected, log)
	for _, entry := range []struct {
		action, target, cause string
		want                  int
	}{
		{"reconcile.job.checked", job, detail.Run.Cause, 1},
		{"reconcile.resume", report.Instance, report.Instance, 1},
		{"actions.reconcile.executed", op.Preview.Intent.NodeID, op.ID, 1},
		{"delivery.reconcile", expected.Slot, "", 2},
		{"delivery.confirmed", expected.Slot + ".success", "", 1},
		{"engine.review.closed", detail.Run.ID, detail.Run.Cause, 1},
	} {
		var n int
		if err := r.db.Read().QueryRowContext(ctx, `SELECT count(*) FROM audit_records
 WHERE action=? AND target=? AND outcome='ok' AND (?='' OR cause=?)`, entry.action, entry.target, entry.cause, entry.cause).Scan(&n); err != nil || n != entry.want {
			t.Fatal("audit mismatch", entry.action, n, err)
		}
	}
}

func checkRecoveredAction(t *testing.T, r *roleLab, operator context.Context, op api.DeviceAction) {
	t.Helper()
	ctx := t.Context()
	s := controls(t, r)
	var queued int
	if err := r.db.Read().QueryRowContext(ctx, "SELECT count(*) FROM action_dispatch").Scan(&queued); err != nil || queued != 0 {
		t.Fatal("device command requeued", err)
	}
	action, err := s.Get(operator, api.ActionRef{ID: op.ID})
	if err != nil || action.State != "unknown" || action.Reason != "restored" || action.Attempts != 1 || action.CheckedAt != 0 {
		t.Fatal("ambiguous device result", action.State, action.Reason, err)
	}
	tasks, err := s.Tasks(operator, api.TaskQuery{State: "pending"})
	if err != nil || len(tasks.Items) != 1 || tasks.Items[0].ID != op.ID {
		t.Fatal("missing manual task", err)
	}
	proof, err := s.ReviewCheck(operator, api.ActionCheck{ID: op.ID, Finding: "executed"})
	if err != nil {
		t.Fatal(err)
	}
	finding := api.ApplyCheck{ID: op.ID, Finding: "executed", Token: proof.Token}
	checked, err := s.CheckResult(operator, finding)
	if err != nil || checked.State != "unknown" || checked.Finding != "executed" || checked.Attempts != 1 {
		t.Fatal("device reconciliation", err)
	}
	if _, err := s.CheckResult(operator, finding); err == nil {
		t.Fatal("duplicated finding")
	}
}

func checkRecoveredDeployment(t *testing.T, d *transferLab, g *graphs.Service, detail api.RunDetail, expected api.DeployBaseline, log string) {
	t.Helper()
	ctx := t.Context()
	f, err := d.db.OpenStored("drill", "release.log")
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(f)
	if closeErr := f.Close(); err != nil || closeErr != nil || string(data) != log {
		t.Fatal("restored log", err, closeErr)
	}
	artifact, err := d.svc.Verify(d.actor, d.file)
	if err != nil || !artifact.Valid || artifact.Digest != expected.Digest {
		t.Fatal("artifact verification", err)
	}
	run, err := g.Progress(d.actor, api.RunRef{ID: detail.Run.ID})
	if err != nil || run.Run.Status != "review" || !run.CanAbandon || len(run.Attempts) != 1 || !run.Attempts[0].Checked {
		t.Error("graph not awaiting reconciliation", run.Run.Status, err)
	}
	ref := api.DeployRef{ProjectID: d.file.ProjectID, ID: expected.Slot}
	dep, err := d.svc.InspectDeployment(d.actor, ref)
	if err != nil || dep.Phase != "switching" || dep.Reconcile == nil || dep.Status != "review" {
		t.Error("deployment not awaiting reconciliation", dep.Status, dep.Phase, err)
	}
	reconcile := func() api.Deployment {
		t.Helper()
		ticket, err := d.svc.ReviewReconcile(d.actor, api.DeployReview{Ref: ref})
		if err != nil {
			t.Fatal(err)
		}
		apply := api.DeployApply{Ref: ref, Token: ticket.Token}
		got, err := d.svc.Reconcile(d.actor, apply)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := d.svc.Reconcile(d.actor, apply); err == nil {
			t.Fatal("replayed confirmation")
		}
		return got
	}
	d.svc.Transfer = func(_ sshexec.Session, req relay.Transfer) (relay.Receipt, error) {
		if req.Action != "reconcile" {
			t.Errorf("unexpected remote operation %s", req.Action)
		}
		return relay.Receipt{}, errors.New("fixture offline")
	}
	if got := reconcile(); got.Status != "review" {
		t.Fatal("unreachable target", got.Status)
	}
	d.svc.Transfer = d.remote
	got := reconcile()
	if got.Status != "success" || got.After != expected || !got.Healthy || d.sends != 1 || d.switches != 1 || d.state != expected {
		t.Fatal("repeated or incorrectly reconciled activation", got.Status, d.sends, d.switches)
	}
	if err := g.Abandon(d.actor, api.RunRef{ID: detail.Run.ID}); err != nil {
		t.Fatal("close checked coordinator", err)
	}
	for range 3 {
		d.worker.Cycle(ctx)
	}
	final, err := g.Progress(d.actor, api.RunRef{ID: detail.Run.ID})
	if err != nil || final.Run.Status != "cancelled" || len(final.Attempts) != 1 || d.sends != 1 || d.switches != 1 || d.state != expected {
		t.Fatal("closing coordinator started a successor", err)
	}
}

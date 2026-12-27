package host

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/host/containersteps"
	"github.com/Yui100901/matrestra/internal/modules/containers"
	control "github.com/Yui100901/matrestra/internal/modules/containers/app"
	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	docker "github.com/Yui100901/matrestra/internal/modules/containers/engine"
	"github.com/Yui100901/matrestra/internal/modules/delivery"
	"github.com/Yui100901/matrestra/internal/modules/engine"
	graphs "github.com/Yui100901/matrestra/internal/modules/engine/app"
	"github.com/Yui100901/matrestra/internal/modules/nodes"
	sshmod "github.com/Yui100901/matrestra/internal/modules/ssh"
	remote "github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/modules/vault"
	vaultapp "github.com/Yui100901/matrestra/internal/modules/vault/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

type containerLab struct {
	*transferLab
	service             *control.Service
	graphs              *graphs.Service
	source, destination api.ContainerTarget
	reviewer            context.Context
	approvalRole        api.Binding
	runtime             *dockerFixture
}

func newContainerLab(t *testing.T, stage string) *containerLab {
	t.Helper()
	return newStagedContainerLab(t, stage, stage)
}

func newStagedContainerLab(t *testing.T, stage, destinationStage string) *containerLab {
	t.Helper()
	lab := newProjectLab(t, nodes.Bundle, vault.Bundle, sshmod.Bundle, engine.Bundle, delivery.Bundle, containers.Bundle)
	project := lab.changeProject(t, api.ProjectChange{Action: "create", Name: "container project"}).ID
	user, actor, role := lab.operator(t, "integrator", "projects.read", "projects.automate", "delivery.read", "delivery.artifacts", "delivery.deploy", "delivery.targets", "delivery.reconcile",
		"delivery.sources", "delivery.checkout", "nodes.read", "ssh.read", "ssh.use", "vault.use", "delivery.request", "delivery.approve", "delivery.execute",
		"containers.read", "containers.image", "containers.capture", "containers.restore", "containers.approve",
		"engine.create", "engine.read", "engine.edit", "engine.publish", "engine.run")
	h := prepareTransfers(t, localRepository(t, lab, project, user, actor, role), stage)
	_, reviewer, approvalRole := h.operator(t, "reviewer", "projects.read", "delivery.read", "delivery.artifacts", "delivery.approve", "containers.read", "containers.approve")
	second := h.svc.Hosts[0]
	second.Stage = destinationStage
	second.Fingerprint = "SHA256:" + strings.Repeat("B", 43)
	h.svc.Hosts = append(h.svc.Hosts, second)
	freeze := h.svc.Freeze
	h.svc.Freeze = func(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (remote.Target, error) {
		v, err := freeze(ctx, tx, a, id)
		if id == "destination" {
			v.Binding.Trusted.Fingerprint = second.Fingerprint
		}
		return v, err
	}
	cfg := h.target.DeployConfig
	cfg.ID, cfg.Revision, cfg.Machine.Target, cfg.Name = "", 0, "destination", "destination"
	ticket, err := h.svc.ReviewTarget(actor, api.TargetReview{Config: cfg, Proof: operatorProof()})
	if err != nil {
		t.Fatal(err)
	}
	dest, err := h.svc.ApplyTarget(actor, api.TargetApply{Config: cfg, Token: ticket.Token})
	if err != nil {
		t.Fatal(err)
	}
	var policies []control.Policy
	for _, v := range []api.DeployTarget{h.target, dest} {
		policies = append(policies, control.Policy{Space: h.space, Project: project, Fingerprint: v.Fingerprint, Engine: "engine-" + v.Machine.Target,
			Socket: "/run/test.sock", Platform: "linux/amd64", Revision: 1})
	}
	g := graphService(t, lab.roleLab)
	svc, err := control.New(h.runtime(), h.keyFor(t, control.KeyPurpose), policies, h.svc.Connect)
	if err != nil {
		t.Fatal(err)
	}
	svc.Project, svc.Graph, svc.Delivery, svc.Vault = h.svc.Project, g, h.svc, h.secrets
	fake := &dockerFixture{source: policies[0].Engine}
	svc.Connect = func(ctx context.Context, a access.Subject, v remote.Target, p control.Policy, guard control.Guard, do func(control.Engine) error) error {
		if err := h.db.Write(ctx, guard); err != nil {
			return err
		}
		if p.Engine != "engine-"+v.Binding.NodeID || a.Space != p.Space {
			return access.ErrDenied
		}
		return do(fake)
	}
	svc.Register(h.worker)
	if err := containersteps.Install(g, svc); err != nil {
		t.Fatal(err)
	}
	g.Register(h.worker)
	h.worker.OnError = func(err error) { t.Error(err) }
	ref := func(v api.DeployTarget) api.ContainerTarget {
		return api.ContainerTarget{ProjectID: project, TargetID: v.ID, Revision: v.Revision}
	}
	return &containerLab{transferLab: h, service: svc, graphs: g, source: ref(h.target), destination: ref(dest), reviewer: reviewer, approvalRole: approvalRole, runtime: fake}
}

type dockerFixture struct {
	control.Engine
	source                                                string
	captures, restores, inspections, deployments, imports int
	afterRestore                                          func()
	unhealthy                                             bool
}

func fixtureImage() domain.Image {
	data := []byte("synthetic-private-layer")
	config := []byte(fmt.Sprintf(`{"architecture":"amd64","os":"linux","rootfs":{"type":"layers","diff_ids":[%q]}}`, domain.Sum(data)))
	raw, _ := json.Marshal(domain.Manifest{SchemaVersion: 2, MediaType: domain.OCI, Config: domain.Describe(domain.Config, config), Layers: []domain.Descriptor{domain.Describe(domain.Raw, data)}})
	return domain.Image{Manifest: raw, Config: config, Layers: [][]byte{data}}
}

func (f *dockerFixture) Inventory(context.Context) (docker.Inventory, error) {
	image := fixtureImage().Pin("linux/amd64")
	return docker.Inventory{
		Containers: []docker.Item{{Name: "app", ID: strings.Repeat("c", 64), WorkingDir: "/app", State: "running", Health: "healthy",
			Image: image.ID, Network: "none", ReadOnly: true, Environment: 1, Mounts: []docker.Attachment{{Type: "volume", Name: "old", Destination: "/data", Access: "rw"}}}},
		Images:  []docker.ImageItem{{ID: image.ID, Platform: image.Platform, Tags: []string{"registry.example/project/app:stable"}, Digests: []string{"registry.example/project/app@" + image.Manifest}}},
		Volumes: []docker.VolumeItem{{Name: "old", Driver: "local", Local: true}},
	}, nil
}
func (f *dockerFixture) Preview(_ context.Context, id string) (docker.Preview, error) {
	return docker.Preview{ID: id, Name: "app", Running: true, Image: fixtureImage().Pin("linux/amd64").ID, Configuration: domain.Sum([]byte("runtime")),
		Mounts: []domain.Mount{{Name: "old", Destination: "/data", Writable: true}}}, nil
}
func (f *dockerFixture) Capture(_ context.Context, v docker.Preview) (domain.Bundle, error) {
	f.captures++
	tree := domain.Tree{{Path: ".", Mode: 0700, Directory: true}, {Path: "data", Mode: 0600, Data: []byte("private-volume-content")}}
	img := fixtureImage()
	return domain.Bundle{Version: 1, Container: v.ID, Source: f.source, Pin: img.Pin("linux/amd64"), Image: img,
		Runtime: domain.Runtime{Entrypoint: []string{"/app"}, Healthcheck: &domain.Healthcheck{Test: []string{"CMD", "/app", "health"}}, Env: []string{"PRIVATE=unprinted-value"}},
		Volumes: []domain.Volume{{Tree: tree, Digest: tree.Digest(), Mount: v.Mounts[0]}}}, nil
}

func (f *dockerFixture) PreviewRestore(_ context.Context, v docker.Target, b []byte) (docker.Receipt, error) {
	pkg, err := domain.Decode(b, v.Digest)
	if err != nil {
		return docker.Receipt{}, err
	}
	return docker.Receipt{Image: pkg.Pin.ID, Configuration: domain.Sum([]byte("runtime")), Mounts: []domain.Mount{{Name: "new", Destination: "/data", Writable: true}}}, nil
}
func (f *dockerFixture) result(ctx context.Context, v docker.Target, b []byte) (docker.Receipt, error) {
	r, err := f.PreviewRestore(ctx, v, b)
	r.Container, r.Health = strings.Repeat("d", 64), "healthy"
	if f.unhealthy {
		r.Health = "unhealthy"
	}
	return r, err
}
func (f *dockerFixture) Restore(ctx context.Context, v docker.Target, b []byte) (docker.Receipt, error) {
	f.restores++
	if f.afterRestore != nil {
		f.afterRestore()
	}
	return f.result(ctx, v, b)
}
func (f *dockerFixture) Reconcile(ctx context.Context, v docker.Target, b []byte) (docker.Receipt, error) {
	f.inspections++
	return f.result(ctx, v, b)
}

func (h *containerLab) capture(t *testing.T) api.ContainerOperation {
	t.Helper()
	out, err := h.service.Preview(h.actor, api.ContainerPreview{Target: h.source, Kind: "capture", ContainerID: strings.Repeat("c", 64), Reason: "写入已冻结"})
	if err != nil || !out.Stop || len(out.Mounts) != 1 || out.State != "preview" {
		t.Fatal("preview", err, out.State)
	}
	return out
}
func (h *containerLab) restore(t *testing.T, id string) api.ContainerOperation {
	t.Helper()
	out, err := h.service.Preview(h.actor, api.ContainerPreview{Target: h.destination, Kind: "restore", PackageID: id, Name: "new-app", Reason: "验证隔离恢复"})
	if err != nil || out.Digest == "" || len(out.Mounts) != 1 || out.Mounts[0].Name != "new" ||
		out.Mounts[0].SourceName != "old" || out.OriginEngine != h.runtime.source || out.OriginName != "app" {
		t.Fatal("preview restore", err)
	}
	return out
}
func (h *containerLab) apply(t *testing.T, v api.ContainerOperation, who context.Context, action string) api.ContainerOperation {
	t.Helper()
	if !slices.Contains(v.Actions, action) && who == h.actor {
		t.Fatal("missing action", action, v.State, v.Actions)
	}
	d := api.ContainerDecision{ContainerRef: v.ContainerRef, Action: action}
	if action == "approve" || action == "reject" || action == "abandon" {
		d.Comment = "已核实风险和影响"
	}
	in := api.ContainerApply{Change: d}
	if action != "request" && action != "inspect" {
		high := action == "approve" || action == "execute" && (v.Kind == "capture" || v.Host.Stage == "production")
		impact, err := h.service.PreviewDecision(who, d)
		if err != nil || impact.RequiresProof != high || (impact.User == "ci") != (action == "execute") {
			t.Fatal("decision", action, impact, err)
		}
		if _, err := h.service.Apply(who, in); err == nil {
			t.Fatal("missing ticket", action)
		}
		review := api.ContainerReview{Change: d}
		if high {
			if _, err := h.service.Review(who, review); err == nil {
				t.Fatal("missing proof", action)
			}
			review.Proof = operatorProof()
		}
		ticket, err := h.service.Review(who, review)
		if err != nil {
			t.Fatal("review", action, err)
		}
		in.Token = ticket.Token
	}
	out, err := h.service.Apply(who, in)
	if err != nil {
		t.Fatal("apply", action, err)
	}
	if _, err = h.service.Apply(who, in); err == nil {
		t.Fatal("ticket replay")
	}
	return out
}
func (h *containerLab) get(t *testing.T, id string) api.ContainerOperation {
	t.Helper()
	list, err := h.service.List(h.actor, api.ContainerQuery{ProjectID: h.source.ProjectID, ID: id})
	if err != nil || len(list.Targets) != 2 || len(list.Items) != 1 {
		t.Fatal("list", err)
	}
	for _, v := range list.Items {
		if v.ID == id {
			return v
		}
	}
	t.Fatal("no operation")
	return api.ContainerOperation{}
}

func TestContainerProductionProtection(t *testing.T) {
	h := newContainerLab(t, "production")
	plan := h.capture(t)
	if !slices.Equal(plan.Actions, []string{"request"}) {
		t.Fatal(plan.Actions)
	}
	checkDenied := func(who context.Context, v api.ContainerOperation, action string) {
		t.Helper()
		in := api.ContainerReview{Change: api.ContainerDecision{ContainerRef: v.ContainerRef, Action: action}, Proof: operatorProof()}
		if action == "approve" {
			in.Change.Comment = "自行核实"
		}
		if _, err := h.service.Review(who, in); err == nil {
			t.Fatal("allowed", action)
		}
	}
	checkDenied(h.actor, plan, "execute")
	pending := h.apply(t, plan, h.actor, "request")
	checkDenied(h.actor, pending, "approve")
	approval := h.apply(t, pending, h.reviewer, "approve")
	checkDenied(h.reviewer, approval, "execute")
	queued := h.apply(t, h.get(t, approval.ID), h.actor, "execute")
	if queued.State != "queued" {
		t.Fatal(queued.State)
	}
	h.worker.Cycle(t.Context())
	done := h.get(t, plan.ID)
	if h.runtime.captures != 1 || done.State != "success" || done.PackageID != plan.ID {
		t.Fatal(done.State, done.Outcome)
	}
	preview := h.restore(t, done.PackageID)
	approved := h.apply(t, h.apply(t, preview, h.actor, "request"), h.reviewer, "approve")
	h.apply(t, h.get(t, approved.ID), h.actor, "execute")
	if err := h.s.Withdraw(h.admin, withdraw(h.approvalRole)); err != nil {
		t.Fatal(err)
	}
	h.worker.Cycle(t.Context())
	if v := h.get(t, approved.ID); v.State != "failed" || h.runtime.restores != 0 {
		t.Fatal("revoked approver", v.State)
	}
}

func TestContainerIndependentDecisions(t *testing.T) {
	h := newContainerLab(t, "production")
	pending := h.apply(t, h.capture(t), h.actor, "request")
	approve := api.ContainerDecision{ContainerRef: pending.ContainerRef, Action: "approve"}
	if _, err := h.service.Review(h.reviewer, api.ContainerReview{Change: approve}); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("missing comment must fail before proof", err)
	}
	reject := api.ContainerDecision{ContainerRef: pending.ContainerRef, Action: "reject", Comment: "尚未确定停写时间"}
	ticket, err := h.service.Review(h.reviewer, api.ContainerReview{Change: reject})
	if err != nil {
		t.Fatal(err)
	}
	approve.Comment = reject.Comment
	edited := reject
	edited.Comment = "调整审批意见"
	for _, d := range []api.ContainerDecision{approve, edited} {
		if _, err := h.service.Apply(h.reviewer, api.ContainerApply{Change: d, Token: ticket.Token}); err == nil {
			t.Fatal("changed decision accepted")
		}
	}
	other := mustLogin(t, h.s, "east", "reviewer", operatorProof().Password)
	if _, err := h.service.Apply(other, api.ContainerApply{Change: reject, Token: ticket.Token}); err == nil {
		t.Fatal("impact crossed sessions")
	}
	h.now = h.now.Add(6 * time.Minute)
	if _, err := h.service.Apply(h.reviewer, api.ContainerApply{Change: reject, Token: ticket.Token}); err == nil {
		t.Fatal("expired impact accepted")
	}
	if v := h.apply(t, pending, h.reviewer, "reject"); v.State != "rejected" || v.Comment == "" {
		t.Fatal("missing rejection")
	}
	pending = h.apply(t, h.capture(t), h.actor, "request")
	h.apply(t, pending, h.actor, "withdraw")
	pending = h.apply(t, h.capture(t), h.actor, "request")
	h.apply(t, pending, h.reviewer, "approve")
	approved := h.get(t, pending.ID)
	execute := api.ContainerDecision{ContainerRef: approved.ContainerRef, Action: "execute"}
	auth, err := h.service.Review(h.actor, api.ContainerReview{Change: execute, Proof: operatorProof()})
	if err != nil {
		t.Fatal(err)
	}
	h.apply(t, approved, h.actor, "withdraw")
	if _, err := h.service.Apply(h.actor, api.ContainerApply{Change: execute, Token: auth.Token}); err == nil {
		t.Fatal("executed a withdrawn approval")
	}
	h.worker.Cycle(t.Context())
	if h.runtime.captures != 0 || h.runtime.restores != 0 {
		t.Fatal("decision dispatched work")
	}
}

func TestContainerProductionPackageCannotEnterTest(t *testing.T) {
	h := newStagedContainerLab(t, "production", "test")
	pending := h.apply(t, h.capture(t), h.actor, "request")
	h.apply(t, pending, h.reviewer, "approve")
	h.apply(t, h.get(t, pending.ID), h.actor, "execute")
	h.worker.Cycle(t.Context())
	done := h.get(t, pending.ID)
	if done.State != "success" || done.PackageID == "" {
		t.Fatal(done.State)
	}
	if _, err := h.service.Preview(h.actor, api.ContainerPreview{Target: h.destination, Kind: "restore",
		PackageID: done.PackageID, Name: "new-app", Reason: "跨环境恢复"}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("production package allowed on test target", err)
	}
}

func TestContainerAbandonOnlyReleasesStoppedWork(t *testing.T) {
	h := newContainerLab(t, "test")
	capture := h.apply(t, h.capture(t), h.actor, "execute")
	h.worker.Cycle(t.Context())
	h.runtime.unhealthy = true
	one, two := h.restore(t, capture.ID), h.restore(t, capture.ID)
	queued := h.apply(t, one, h.actor, "execute")
	for _, d := range []api.ContainerDecision{
		{ContainerRef: two.ContainerRef, Action: "execute"},
		{ContainerRef: queued.ContainerRef, Action: "inspect"},
		{ContainerRef: queued.ContainerRef, Action: "abandon", Comment: "任务未结束"},
	} {
		if _, err := h.service.PreviewDecision(h.actor, d); err == nil {
			t.Fatal("host lock bypassed", d.Action)
		}
		if _, err := h.service.Apply(h.actor, api.ContainerApply{Change: d}); err == nil {
			t.Fatal("host lock bypassed at apply", d.Action)
		}
	}
	h.worker.Cycle(t.Context())
	closed := h.apply(t, h.get(t, queued.ID), h.actor, "abandon")
	if closed.State != "abandoned" || closed.Outcome == "" || h.runtime.restores != 1 || h.runtime.inspections != 0 {
		t.Fatal("abandoned operation changed remote state")
	}
	if _, err := h.service.PreviewDecision(h.actor, api.ContainerDecision{ContainerRef: two.ContainerRef, Action: "execute"}); err != nil {
		t.Fatal("host lock not released", err)
	}
}

func TestContainerLostReceipt(t *testing.T) {
	h := newContainerLab(t, "test")
	plan := h.apply(t, h.capture(t), h.actor, "execute")
	h.worker.Cycle(t.Context())
	done := h.get(t, plan.ID)
	if done.State != "success" || !domain.Digest(done.Digest) {
		t.Fatal(done.State, done.Outcome)
	}
	if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		var sealed, snapshot []byte
		if err := tx.QueryRowContext(ctx, "SELECT ciphertext,snapshot FROM containers_packages p JOIN containers_operations o USING(space_id,project_id,id) WHERE id=?", done.ID).Scan(&sealed, &snapshot); err != nil {
			return err
		}
		for _, v := range [][]byte{sealed, snapshot} {
			if bytes.Contains(v, []byte("private-volume-content")) || bytes.Contains(v, []byte("unprinted-value")) {
				return errors.New("unsealed data")
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	restore := h.apply(t, h.restore(t, done.ID), h.actor, "execute")
	h.runtime.afterRestore = func() { h.now = h.now.Add(2 * time.Second) }
	job, err := h.bus.Claim(t.Context(), rand.Text(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	execute := h.worker.Handlers[work.Route{Module: "containers", Name: "transfer"}]
	if _, err = execute(t.Context(), job); !errors.Is(err, work.ErrLease) {
		t.Fatal("expired receipt", err)
	}
	// Drop the entire SQL connection pool, in-memory service, instance
	// subkey and worker. The replacement must rely on the persisted intent.
	h.reopen()
	h.s = newAccounts(t, h.lab)
	rt := h.roleLab.runtime()
	h.secrets, err = vaultapp.New(rt, h.keyFor(t, vaultapp.KeyPurpose))
	if err != nil {
		t.Fatal(err)
	}
	h.svc.Runtime, h.svc.Vault = rt, h.secrets
	again, err := control.New(rt, h.keyFor(t, control.KeyPurpose), h.service.Policies, h.svc.Connect)
	if err != nil {
		t.Fatal(err)
	}
	again.Delivery, again.Vault, again.Project, again.Connect = h.svc, h.secrets, h.svc.Project, h.service.Connect
	h.service = again
	restart := work.NewWorker(h.bus)
	h.service.Register(restart)
	restart.OnError = func(err error) { t.Error(err) }
	restart.Cycle(t.Context())
	result := h.get(t, restore.ID)
	if result.State != "success" || result.Health != "healthy" || h.runtime.restores != 1 || h.runtime.inspections != 1 {
		t.Fatal(result.State, result.Outcome, h.runtime.restores, h.runtime.inspections)
	}
}

func TestContainerInventoryRequiresProjectAccessBeforeLookup(t *testing.T) {
	h := newContainerLab(t, "test")
	_, who, _ := h.operator(t, "reader", "projects.read", "delivery.read", "delivery.artifacts")
	missing := h.source
	missing.TargetID = "absent"
	for _, ref := range []api.ContainerTarget{missing, h.source} {
		if _, err := h.service.Inventory(who, ref); !errors.Is(err, access.ErrDenied) {
			t.Fatal("unauthorized target lookup", err)
		}
	}
	got, err := h.service.Inventory(h.actor, h.source)
	if err != nil || len(got.Containers) != 1 || got.Containers[0].Environment != 1 {
		t.Fatal("authorized inventory", err)
	}
}

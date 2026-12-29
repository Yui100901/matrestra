//go:build complete

package host

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/catalog"
	"github.com/Yui100901/matrestra/internal/modules/delivery"
	spec "github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	relay "github.com/Yui100901/matrestra/internal/modules/delivery/runner"
	"github.com/Yui100901/matrestra/internal/modules/engine"
	graphs "github.com/Yui100901/matrestra/internal/modules/engine/app"
	"github.com/Yui100901/matrestra/internal/modules/engine/domain"
	"github.com/Yui100901/matrestra/internal/modules/https"
	iam "github.com/Yui100901/matrestra/internal/modules/iam/domain"
	"github.com/Yui100901/matrestra/internal/modules/mqtt"
	"github.com/Yui100901/matrestra/internal/modules/nodes"
	"github.com/Yui100901/matrestra/internal/modules/projects"
	sshmod "github.com/Yui100901/matrestra/internal/modules/ssh"
	remote "github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/modules/vault"
	"github.com/Yui100901/matrestra/internal/modules/wss"
	"github.com/Yui100901/matrestra/internal/platform/access"
	sshexec "github.com/Yui100901/matrestra/internal/platform/remote"
)

// Use the real build provider's authorization. No shell is run. The artifact
// passed to the deployment graphs is a separate fixture in the same database.
type capacityBuild struct {
	buildStep
	calls int
	pulse func()
}

func (b *capacityBuild) Execute(_ context.Context, op graphs.Operation) (domain.Result, error) {
	b.calls++
	b.pulse()
	return buildOutcome(api.BuildResult{ID: op.Job.ID, Status: "success"}, nil)
}

// Race each duplicate pair on the same start gate as all three SDK clients.
// Either the old or the renewed commercial expiry can be observed in flight.
func capacityPulse(t *testing.T, n *sampleNetwork, renewals int, approve func() error) {
	t.Helper()
	h := n.lab
	const size = 3
	var starts, refreshed, expires [size]int64
	for i, c := range n.clients {
		starts[i], refreshed[i] = c.lease.StartedAt, c.lease.RefreshedAt
		expires[i] = h.license(t, c.key.ID).ExpiresAt
	}
	jobs := size
	var cmd api.ApplyLicense
	if approve != nil {
		jobs += 4
		cmd = h.command(t, h.seller, changeLicense(h.license(t, n.clients[0].key.ID), "renew", sampleRenewSeconds))
	}
	var beats [size]sampleBeat
	var applied [2]api.LicenseResult
	var errs [4]error
	start := time.Now()
	concurrentSample(jobs, func(i int) {
		switch {
		case i < size:
			beats[i] = n.pulse(t.Context(), i, start)
		case i < size+2:
			applied[i-size], errs[i-size] = h.licensing.Apply(h.seller, cmd)
		default:
			errs[i-size] = approve()
		}
	})
	for i, b := range beats {
		if !b.OK || starts[i] != 0 && starts[i] != b.StartedMS || b.RefreshedMS < refreshed[i] {
			t.Fatal("missing or replaced seat", sampleProtocols[i])
		}
		if b.LicenseMS != expires[i] && !(approve != nil && i == 0 && b.LicenseMS == expires[i]+sampleRenewSeconds*1000) {
			t.Fatal("wrong commercial expiry", sampleProtocols[i])
		}
	}
	if approve != nil {
		if errs[0] != nil || errs[1] != nil || applied[0].Repeated == applied[1].Repeated ||
			applied[0].Revision != cmd.Change.Revision+1 || applied[1].Revision != applied[0].Revision ||
			h.license(t, n.clients[0].key.ID).ExpiresAt != expires[0]+sampleRenewSeconds*1000 {
			t.Fatal("renewal replay")
		}
		if !(errs[2] == nil && errors.Is(errs[3], access.ErrDenied) || errs[3] == nil && errors.Is(errs[2], access.ErrDenied)) {
			t.Fatal("approval replay", errs[2], errs[3])
		}
	}
	ledger := n.reconcile(t)
	if !ledger.matches(size, size, renewals) {
		t.Fatal("seat and renewal ledger", ledger)
	}
	t.Logf("HTTPS/WSS/MQTTS 1/1/1, seats %d, renewals %d, added seconds %d, approval race %t", ledger.Seats, ledger.Renewals, ledger.AddedSeconds, approve != nil)
}

// Advance only a separate IAM fixture. Never move the clock of live clients.
func TestCapacityApprovalExpiry(t *testing.T) {
	h := featureFixture(t, catalog.Bundle, nodes.Bundle)
	inv := nodeService(h)
	_, planner, _ := h.operator(t, "planner", "nodes.types", "nodes.create", "nodes.define", "nodes.read", "nodes.manage", "nodes.groups")
	_, reviewer, _ := h.operator(t, "reviewer", "nodes.read", "nodes.approve")
	node := addNode(t, inv, planner, nodeType(t, inv, planner, "sensor"), "device")
	group := saveGroup(t, inv, planner, api.NodeGroup{Name: "sample", Members: []api.NodePlacement{{ID: node.ID, Revision: node.Revision, SceneRole: "sensor"}}})
	snap, err := inv.Freeze(planner, group)
	if err != nil || len(snap.HighRisk) != 1 {
		t.Fatal("freeze", err)
	}
	ticket, err := inv.ApprovalReview(reviewer, api.FreezeReview{ID: snap.ID, Proof: operatorProof()})
	if err != nil || ticket.ExpiresAt <= h.now.UnixMilli() {
		t.Fatal("ticket", err)
	}
	h.now = time.UnixMilli(ticket.ExpiresAt)
	if err := inv.Approve(reviewer, api.ApproveGroup{ID: snap.ID, Token: ticket.Token}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("accepted expired ticket", err)
	}
	if _, err := inv.Validate(planner, api.FreezeRef{ID: snap.ID}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("expired approval had an effect", err)
	}
	approveTargets(t, inv, reviewer, snap.ID)
	if _, err := inv.Validate(planner, api.FreezeRef{ID: snap.ID}); err != nil {
		t.Fatal("fresh ticket", err)
	}
}

// Both targets use prepareTransfers' local adapter. Keep the production
// fingerprint distinct from the machine allowed to build and deploy to test.
func capacityProduction(t *testing.T, h *transferLab) api.DeployTarget {
	t.Helper()
	host := h.svc.Hosts[0]
	host.Stage, host.Root = "production", "/srv/production"
	host.Fingerprint = "SHA256:" + strings.Repeat("B", 43)
	h.svc.Hosts = append(h.svc.Hosts, host)
	freeze := h.svc.Freeze
	h.svc.Freeze = func(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (remote.Target, error) {
		dest, err := freeze(ctx, tx, a, id)
		if id == "production" {
			dest.Binding.Trusted.Fingerprint = host.Fingerprint
		}
		return dest, err
	}
	c := h.target.DeployConfig
	c.ID, c.Revision, c.Name = "", 0, "production"
	c.Machine.Target, c.Machine.Reference = "production", "productionRef"
	dest, err := h.svc.ApplyTarget(h.actor, api.TargetApply{Config: c})
	if err != nil || dest.Stage != "production" || !dest.Probe || dest.Fingerprint == h.target.Fingerprint || h.target.Stage != "test" {
		t.Fatal("separate production target", err)
	}
	return dest
}

func capacityPublish(t *testing.T, g *graphs.Service, h *transferLab, name string, draft api.GraphDraft) api.GraphRef {
	t.Helper()
	in := api.SaveGraph{Name: name, ProjectID: h.target.ProjectID, Draft: draft}
	saved, err := g.Save(h.actor, in)
	if err != nil {
		t.Fatal("save", name, err)
	}
	in.ID, in.Revision, in.ProjectID = saved.ID, saved.Revision, ""
	preview, err := g.Preview(h.actor, in)
	if err != nil || preview.Plan == nil {
		t.Fatal("preview", name, err)
	}
	graph, err := g.Publish(h.actor, api.PublishGraph{ID: saved.ID, Revision: saved.Revision, Digest: preview.Plan.Digest})
	if err != nil {
		t.Fatal("publish", name, err)
	}
	return api.GraphRef{ID: saved.ID, Version: graph.Version}
}

// The independent decision here is about high-risk inventory targets. It
// gives no deployment rights. Production is gated by the running principal.
func TestCapacityApprovalOverlap(t *testing.T) {
	h := licenseFixture(t, https.Bundle, wss.Bundle, mqtt.Bundle, projects.Bundle, vault.Bundle, sshmod.Bundle, engine.Bundle, delivery.Bundle)
	h.bus.Now = time.Now
	common := []string{"projects.read", "projects.automate", "ssh.read", "ssh.use", "delivery.read", "delivery.artifacts", "engine.read", "engine.run"}
	user, dev, grant := h.operator(t, "developer", append(common, "projects.manage", "projects.create", "delivery.sources", "delivery.checkout",
		"delivery.configure", "delivery.build", "delivery.targets", "engine.create", "engine.edit", "engine.publish")...)
	tester, qa, _ := h.operator(t, "tester", append(common, "delivery.deploy")...)
	release, pub, _ := h.operator(t, "release", append(common, "delivery.deploy")...)
	execute := h.bind(t, release, h.create(t, "production", "delivery.read", "delivery.artifacts", "delivery.execute"), iam.Whole)
	_, planner, _ := h.operator(t, "planner", "nodes.read", "nodes.manage", "nodes.groups", "nodes.approve")
	_, reviewer, reviewGrant := h.operator(t, "reviewer", "nodes.read", "nodes.approve")

	p := &projectLab{roleLab: h.roleLab, service: projectService(h.runtime()), ctx: dev}
	project := p.changeProject(t, api.ProjectChange{Action: "create", Name: "capacity"})
	d := prepareTransfers(t, localRepository(t, p, project.ID, user, dev, grant), "test")
	production := capacityProduction(t, d)
	s := d.svc
	s.Builders = []spec.Builder{{Space: d.space, User: "ci", Fingerprint: d.target.Fingerprint}}
	profile, err := s.ApplyBuild(dev, api.BuildApply{Profile: api.BuildProfile{
		ProjectID: project.ID, Machine: d.target.Machine, Name: "build", Script: "printf sample", Timeout: 60}})
	if err != nil {
		t.Fatal("build profile", err)
	}
	g := graphService(t, h.roleLab)
	g.CheckProject, s.Graph = p.service.CheckGraphProject, g
	builder := &capacityBuild{buildStep: buildStep{s}}
	if err := g.Install(graphs.Provider{Spec: spec.Shell(), Handler: builder}, graphs.Provider{Spec: spec.Deploy(), Handler: deployStep{s}}); err != nil {
		t.Fatal(err)
	}
	g.Register(d.worker)
	d.worker.OnError = func(err error) { t.Error(err) }
	build := capacityPublish(t, g, d, "build", graphSequence(buildNode(profile, "compile")))
	test := capacityPublish(t, g, d, "test", deploymentChain(d.target))
	prod := capacityPublish(t, g, d, "production", deploymentChain(production))

	issue := h.issueChange(3)
	issue.Terms.SeatLimit, issue.Terms.BindingLimit, issue.Terms.DurationSeconds = 1, 1, sampleInitialSeconds
	n := prepareNetwork(t, h, h.writeLicense(t, issue).Keys)
	_, clients := n.register(t)
	for i, client := range clients {
		if !client.OK || client.Protocol != sampleProtocols[i] {
			t.Fatal("registration", i)
		}
	}
	if !n.reconcile(t).matches(3, 0, 0) {
		t.Fatal("registration consumed seats")
	}

	inv := nodeService(h.roleLab)
	group := api.NodeGroup{Name: "sample"}
	for _, c := range n.clients {
		node := c.device.h.node
		group.Members = append(group.Members, api.NodePlacement{ID: node.ID, Revision: node.Revision, SceneRole: "sensor"})
	}
	snap, err := inv.Freeze(planner, saveGroup(t, inv, planner, group))
	if err != nil || len(snap.HighRisk) != 3 {
		t.Fatal("high-risk snapshot", err)
	}
	ref := api.FreezeRef{ID: snap.ID}
	review := api.FreezeReview{ID: snap.ID, Proof: operatorProof()}
	if _, err := inv.ApprovalReview(planner, review); !errors.Is(err, access.ErrDenied) {
		t.Fatal("self approval", err)
	}
	ticket, err := inv.ApprovalReview(reviewer, review)
	if err != nil {
		t.Fatal("review", err)
	}
	approve := func() error { return inv.Approve(reviewer, api.ApproveGroup{ID: snap.ID, Token: ticket.Token}) }

	// Pulse inside the worker's effect boundary, never inside a DB transaction.
	// The test stage races two copies each of one approval and one renewal.
	builder.pulse = func() { capacityPulse(t, n, 0, nil) }
	prodRemote := &transferLab{deliveryLab: d.deliveryLab, state: d.state}
	s.Transfer = func(session sshexec.Session, r relay.Transfer) (relay.Receipt, error) {
		target, review := d, approve
		if r.Root == s.Hosts[1].Root {
			target, review = prodRemote, nil
		} else if r.Root != s.Hosts[0].Root {
			return relay.Receipt{}, access.ErrDenied
		}
		if r.Action == "stage" {
			capacityPulse(t, n, 1, review)
		}
		return target.remote(session, r)
	}
	run := func(actor context.Context, graph api.GraphRef, want string, revoke *api.Binding) string {
		t.Helper()
		in := api.StartGraph{GraphRef: graph, Key: rand.Text(), Entry: "entry"}
		node := "compile"
		if graph != build {
			node = "deploy1"
			in.Inputs = []api.GraphValue{{Name: "file", Value: d.file.ID}}
		}
		run, err := g.Start(actor, in)
		if err != nil {
			t.Fatal("start", err)
		}
		replay, err := g.Start(actor, in)
		if err != nil || replay.ID != run.ID {
			t.Fatal("duplicate start", err)
		}
		if revoke != nil {
			queued, err := g.Progress(actor, api.RunRef{ID: run.ID})
			if err != nil || len(queued.Attempts) != 1 || queued.Attempts[0].Status != "queued" {
				t.Fatal("expected queued operation before withdrawal", err)
			}
			if err := h.s.Withdraw(h.admin, withdraw(*revoke)); err != nil {
				t.Fatal(err)
			}
		}
		for range 9 {
			d.worker.Cycle(t.Context())
		}
		detail, err := g.Progress(actor, api.RunRef{ID: run.ID})
		got := detail.Run.Status
		if got == "cancelled" && slices.ContainsFunc(detail.Steps, func(step api.RunStep) bool {
			return step.Node == node && step.Status == "cancelled" && step.Reason == "denied"
		}) {
			got = "denied"
		}
		if err != nil || got != want {
			t.Fatal("graph outcome", got, "want", want, err)
		}
		return run.ID
	}
	run(qa, build, "denied", nil)
	run(dev, build, "success", nil)
	if _, err := inv.Validate(planner, ref); !errors.Is(err, access.ErrDenied) {
		t.Fatal("unapproved targets", err)
	}
	testID := run(qa, test, "success", nil)
	if frozen, err := inv.Validate(planner, ref); err != nil || frozen.ID != snap.ID {
		t.Fatal("independent approval", err)
	}
	run(qa, prod, "denied", nil)
	if d.sends != 1 || d.switches != 1 || prodRemote.sends != 0 || prodRemote.switches != 0 {
		t.Fatal("test role reached production")
	}
	prodID := run(pub, prod, "success", nil)
	run(pub, prod, "denied", &execute)
	pending, err := inv.Freeze(planner, snap.Group)
	if err != nil || pending.ID == snap.ID {
		t.Fatal("second snapshot", err)
	}
	unspent, err := inv.ApprovalReview(reviewer, api.FreezeReview{ID: pending.ID, Proof: operatorProof()})
	if err != nil {
		t.Fatal("review before withdrawal", err)
	}
	if err := h.s.Withdraw(h.admin, withdraw(reviewGrant)); err != nil {
		t.Fatal(err)
	}
	if err := inv.Approve(reviewer, api.ApproveGroup{ID: pending.ID, Token: unspent.Token}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("revoked reviewer committed a pending approval", err)
	}
	if _, err := inv.Validate(planner, ref); !errors.Is(err, access.ErrDenied) {
		t.Fatal("revoked reviewer still valid", err)
	}
	page, err := s.Deployments(dev, api.DeploymentQuery{ProjectID: project.ID})
	if err != nil || len(page.Items) != 2 || d.sends != 1 || d.switches != 1 || prodRemote.sends != 1 || prodRemote.switches != 1 || builder.calls != 1 {
		t.Fatal("unexpected effects", d.sends, d.switches, prodRemote.sends, prodRemote.switches, builder.calls, err)
	}
	expected := map[string]struct{ stage, member string }{testID: {"test", tester.ID}, prodID: {"production", release.ID}}
	for _, item := range page.Items {
		want, ok := expected[item.RunID]
		if !ok || item.Status != "success" || !item.Healthy || item.Member != want.member || item.Target.Stage != want.stage || item.Artifact.ID != d.file.ID {
			t.Fatal("unmatched deployment receipt")
		}
		delete(expected, item.RunID)
	}
	if len(expected) != 0 || !n.reconcile(t).matches(3, 3, 1) {
		t.Fatal("missing deployment or seat")
	}
	t.Log("one build, one test switch, one production switch, unauthorized build and two production runs denied, pending and completed approvals blocked after withdrawal")
}

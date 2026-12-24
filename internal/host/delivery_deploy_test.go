//go:build delivery || containers || complete

package host

import (
	"crypto/rand"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	relay "github.com/Yui100901/matrestra/internal/modules/delivery/runner"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"golang.org/x/crypto/ssh"
)

func (b *buildLab) policy(key, stage, probe string) {
	r := b.machines[key]
	b.svc.Hosts = append(b.svc.Hosts, domain.Host{Space: b.space, Root: "/srv/releases", User: "ci", Stage: stage, Probe: probe, Fingerprint: r.binding.Trusted.Fingerprint, Revision: 1})
}
func (b *buildLab) target(t *testing.T, key, service string) api.DeployTarget {
	t.Helper()
	in := api.DeployConfig{Name: key + " " + service, Service: service, ProjectID: b.set.ProjectID, Machine: b.uses[key]}
	review, err := b.svc.ReviewTarget(b.actor, api.TargetReview{Config: in, Proof: operatorProof()})
	if err != nil {
		t.Fatal("review target", err)
	}
	dst, err := b.svc.ApplyTarget(b.actor, api.TargetApply{Config: in, Token: review.Token})
	if err != nil {
		t.Fatal("target", err)
	}
	return dst
}
func deployInput(dst api.DeployTarget, v api.Artifact) api.DeployInput {
	return api.DeployInput{ProjectID: dst.ProjectID, TargetID: dst.ID, Revision: dst.Revision, ArtifactID: v.ID}
}
func deploymentRef(p api.DeployPlan) api.DeployRef {
	return api.DeployRef{ProjectID: p.Input.ProjectID, ID: p.ID}
}
func (b *buildLab) schedule(t *testing.T, dst api.DeployTarget, v api.Artifact) api.DeployRef {
	t.Helper()
	p, err := b.svc.PreviewDeploy(b.actor, deployInput(dst, v))
	if err != nil {
		t.Fatal("plan", err)
	}
	ref := deploymentRef(p)
	ticket, err := b.svc.ReviewDeploy(b.actor, api.DeployReview{Ref: ref, Proof: operatorProof()})
	if err != nil {
		t.Fatal("verify", err)
	}
	req := api.DeployApply{Ref: ref, Token: ticket.Token}
	job, err := b.svc.ApplyDeploy(b.actor, req)
	if err != nil || job.Phase != "queued" || job.JobID == "" {
		t.Fatal("schedule", job.Phase, err)
	}
	if _, err = b.svc.ApplyDeploy(b.actor, req); err == nil {
		t.Fatal("replay")
	}
	return ref
}
func (b *buildLab) deployment(t *testing.T, ref api.DeployRef, want string) api.Deployment {
	t.Helper()
	d, err := b.svc.InspectDeployment(b.actor, ref)
	if err != nil || d.Status != want {
		t.Fatal("result", d.ID, d.Status, d.Phase, d.Reason, err)
	}
	return d
}
func (b *buildLab) reconcile(t *testing.T, ref api.DeployRef) api.Deployment {
	t.Helper()
	review, err := b.svc.ReviewReconcile(b.actor, api.DeployReview{Ref: ref, Proof: operatorProof()})
	if err != nil {
		t.Fatal("review recovery", err)
	}
	result, err := b.svc.Reconcile(b.actor, api.DeployApply{Ref: ref, Token: review.Token})
	if err != nil {
		t.Fatal("recovery", err)
	}
	return result
}
func (b *buildLab) readCurrent(t *testing.T, key, service, suffix string) string {
	t.Helper()
	var out string
	if err := b.machines[key].helper(`import json,sys
from pathlib import Path
service,suffix=json.load(sys.stdin)
path=Path("/srv/releases")/service/"current"
if suffix: path=path/suffix
json.dump(path.read_text(),sys.stdout)`, []string{service, suffix}, &out); err != nil {
		t.Fatal("read back", err)
	}
	return out
}

func TestOptInP4Deploy(t *testing.T) {
	b := newBuildLab(t, []string{"build", "test"}, "delivery.artifacts", "delivery.deploy", "delivery.targets", "delivery.reconcile")
	b.policy("test", "test", "")
	service := "demo" + strings.ToLower(rand.Text())
	dst := b.target(t, "test", service)
	alias := b.target(t, "test", service)
	other := b.target(t, "test", service+"b")
	p := b.profile(t, api.BuildProfile{Name: "跨机", Products: []api.BuildProduct{{Name: "app", Path: "one", Kind: "file"}, {Name: "two", Path: "two", Kind: "file"}}, Script: "printf first >one; printf second >two"})
	files := b.products(t, p)
	ref := b.schedule(t, dst, files[1])
	if _, err := b.svc.PreviewDeploy(b.actor, deployInput(alias, files[0])); !errors.Is(err, access.ErrConflict) {
		t.Fatal("alias lock", err)
	}
	second := b.schedule(t, other, files[0])
	for range 2 {
		b.worker.Cycle(t.Context())
	}
	x := b.deployment(t, ref, "success")
	y := b.deployment(t, second, "success")
	if x.After.Digest != files[1].Digest || y.After.Digest != files[0].Digest || b.readCurrent(t, "test", service, "") != "second" {
		t.Fatal("wrong data")
	}
	t.Log("cross-host", x.ID, x.After.Digest)
	sent := 0
	b.svc.Transfer = func(c *ssh.Client, r relay.Transfer) (relay.Receipt, error) {
		reply, err := relay.Deploy(c, r)
		if r.Action == "activate" && err == nil {
			sent++
			return relay.Receipt{}, errors.New("drop acknowledgement")
		}
		return reply, err
	}
	lost := b.schedule(t, alias, files[0])
	b.worker.Cycle(t.Context())
	b.deployment(t, lost, "review")
	if _, err := b.svc.PreviewDeploy(b.actor, deployInput(dst, files[1])); !errors.Is(err, access.ErrConflict) {
		t.Fatal("lock after loss", err)
	}
	if got := b.reconcile(t, lost); got.Status != "success" || sent != 1 || got.Before.Slot != x.ID || b.readCurrent(t, "test", service, "") != "first" {
		t.Fatal("lost ack", got.Status, sent)
	}
	b.svc.Transfer = func(c *ssh.Client, r relay.Transfer) (relay.Receipt, error) {
		if r.Action == "stage" {
			return relay.Receipt{}, errors.New("interrupted")
		}
		return relay.Deploy(c, r)
	}
	broken := b.schedule(t, dst, files[1])
	b.worker.Cycle(t.Context())
	b.deployment(t, broken, "review")
	if v := b.reconcile(t, broken); v.Status != "failed" || v.Phase != "aborted" {
		t.Fatal("fence abandoned transfer", v.Status, v.Phase)
	}
	b.svc.Transfer = nil
	history := b.schedule(t, dst, files[1])
	b.worker.Cycle(t.Context())
	again := b.deployment(t, history, "success")
	builds, err := b.svc.Builds(b.actor, api.ProjectRef{ID: b.set.ProjectID})
	if err != nil || len(builds.Recent) != 1 || again.Artifact.ID != files[1].ID {
		t.Fatal("history rebuilt", err)
	}
	dir := b.profile(t, api.BuildProfile{Name: "目录", Products: []api.BuildProduct{{Name: "site", Kind: "directory", Path: "site"}}, Script: "mkdir -p site/assets; echo index >site/assets/page"})
	tree := b.products(t, dir)
	site := b.schedule(t, dst, tree[0])
	b.worker.Cycle(t.Context())
	b.deployment(t, site, "success")
	if b.readCurrent(t, "test", service, "assets/page") != "index\n" {
		t.Fatal("directory mismatch")
	}
	stale := b.schedule(t, dst, files[0])
	b.now = b.now.Add(11 * time.Minute)
	b.worker.Cycle(t.Context())
	b.deployment(t, stale, "failed")
}

func TestOptInP4Upstream(t *testing.T) {
	b := newBuildLab(t, []string{"build", "test"}, "delivery.artifacts", "delivery.deploy", "delivery.targets", "engine.rules")
	b.policy("test", "test", "")
	service := "up" + strings.ToLower(rand.Text())
	dst := b.target(t, "test", service)
	v := dst.ID + "@" + strconv.FormatInt(dst.Revision, 10)
	p := b.profile(t, api.BuildProfile{Name: "分发", Products: []api.BuildProduct{{Name: "skip", Kind: "file", Path: "one"}, {Name: "ship", Kind: "file", Path: "two"}}, Script: "printf skip >one; printf selected >two"})
	parent := graphSequence(buildNode(p, "make"))
	for _, name := range []string{"artifact", "secondary"} {
		parent.Nodes[2].Outputs = append(parent.Nodes[2].Outputs, api.GraphPort{Name: name, Kind: "artifact", Required: true})
		parent.Nodes[2].Inputs = append(parent.Nodes[2].Inputs, api.GraphInput{Name: name, Port: name, From: "make"})
	}
	source := publishGraph(t, b.graph, b.actor, parent)
	child := graphSequence(api.GraphNode{ID: "install", Type: "delivery.deploy", Version: 1, Inputs: []api.GraphInput{{Name: "target", Value: &v}, {Name: "artifact", From: "entry", Port: "chosen"}}})
	child.Nodes[0].Sources = []string{"UPSTREAM"}
	child.Nodes[0].Parameters = []api.GraphPort{{Name: "chosen", Kind: "artifact", Required: true}}
	next := publishGraph(t, b.graph, b.actor, child)
	r := &ruleLab{roleLab: b.roleLab, svc: b.graph, operatorCtx: b.actor}
	r.enable(t, api.RuleSpec{Source: "UPSTREAM", Upstream: source, GraphID: next.ID, Version: next.Version, Entry: "entry", Artifact: &api.ArtifactBinding{End: "end", Output: "secondary", Parameter: "chosen"}})
	start, err := b.graph.Start(b.actor, api.StartGraph{GraphRef: source, Entry: "entry", Key: rand.Text()})
	if err != nil {
		t.Fatal(err)
	}
	for range 5 {
		b.worker.Cycle(t.Context())
	}
	runs, err := b.graph.History(b.actor, next)
	if err != nil || len(runs) != 1 || runs[0].Parent != start.ID || runs[0].Status != "success" {
		t.Fatal(runs, err)
	}
	history, err := b.svc.Deployments(b.actor, api.DeploymentQuery{ProjectID: dst.ProjectID})
	if err != nil || len(history.Items) != 1 || history.Items[0].Artifact.Product.Name != "ship" || history.Items[0].Artifact.RunID != start.ID || b.readCurrent(t, "test", service, "") != "selected" {
		t.Fatal("unexpected transfer", err)
	}
	t.Log("upstream", start.ID, "child", runs[0].ID, "deployment", history.Items[0].ID)
}

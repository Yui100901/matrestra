//go:build delivery || containers || complete

package host

import (
	"context"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery"
	spec "github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/modules/delivery/gitstore"
	"github.com/Yui100901/matrestra/internal/modules/engine"
	graphs "github.com/Yui100901/matrestra/internal/modules/engine/app"
	"github.com/Yui100901/matrestra/internal/modules/nodes"
	remote "github.com/Yui100901/matrestra/internal/modules/ssh"
	"github.com/Yui100901/matrestra/internal/modules/vault"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

type buildLab struct {
	*deliveryLab
	machines map[string]*sshLab
	uses     map[string]api.ProjectUse
	graph    *graphs.Service
	worker   *work.Worker
	space    string
}

func p4File(t *testing.T, key string) string {
	t.Helper()
	root := os.Getenv("MATRESTRA_P4_FIXTURE")
	if root == "" {
		t.Skip("requires isolated disposable P4 hosts")
	}
	b, err := os.ReadFile(filepath.Join(root, key))
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(b))
}

func newBuildLab(t *testing.T, hosts []string, extra ...string) *buildLab {
	t.Helper()
	if os.Getenv("MATRESTRA_P4_FIXTURE") == "" {
		t.Skip("requires disposable SSH targets")
	}
	h := newProjectLab(t, nodes.Bundle, vault.Bundle, remote.Bundle, engine.Bundle, delivery.Bundle)
	h.service = projectService(h.runtime())
	points := []string{"nodes.types", "nodes.define", "nodes.create", "nodes.read", "nodes.manage", "ssh.read", "ssh.probe", "ssh.manage", "ssh.observe", "ssh.trust", "ssh.use", "vault.manage", "vault.use", "catalog.read", "projects.read", "projects.automate", "delivery.read", "delivery.sources", "delivery.checkout", "delivery.configure", "delivery.build", "engine.create", "engine.read", "engine.edit", "engine.publish", "engine.run"}
	member, actor, role := h.operator(t, "builder", append(points, extra...)...)
	b, p := registerBuildHosts(t, h, member, actor, hosts)
	b.deliveryLab = localRepository(t, h, p.ID, member, actor, role)
	b.installProviders(t)
	return b
}

func registerBuildHosts(t *testing.T, h *projectLab, member api.Member, actor context.Context, hosts []string) (*buildLab, api.Project) {
	t.Helper()
	me, err := h.s.Me(actor)
	if err != nil {
		t.Fatal(err)
	}
	b := &buildLab{machines: map[string]*sshLab{}, uses: map[string]api.ProjectUse{}, space: me.Space.ID}
	p := h.changeProject(t, api.ProjectChange{Action: "create", Name: "构建测试"})
	for _, key := range hosts {
		r := registerSSH(t, h.roleLab, member, actor, p4File(t, key+".addr"), "ci", p4File(t, key+".pwd"), key)
		r.observe(t, p4File(t, key+".pin"))
		r.applySSH(t, api.SSHChange{Action: "trust", Identity: r.binding.Observed})
		b.machines[key] = r
		p = h.changeProject(t, api.ProjectChange{Action: "environment", Name: key, ProjectID: p.ID, Revision: p.Revision})
		d, err := h.service.Detail(h.ctx, api.ProjectRef{ID: p.ID})
		if err != nil {
			t.Fatal(err)
		}
		var env string
		for _, e := range d.Environments {
			if e.Name == key {
				env = e.ID
			}
		}
		p = h.changeProject(t, api.ProjectChange{Action: "link", ProjectID: p.ID, Revision: p.Revision, Environment: env, EnvironmentRevision: 1, Target: r.binding.NodeID, TargetRevision: r.binding.NodeRevision, Entry: "delivery", Fields: []string{"summary"}})
		d, err = h.service.Detail(h.ctx, api.ProjectRef{ID: p.ID})
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range d.References {
			if l.Environment == env {
				b.uses[key] = api.ProjectUse{ProjectID: p.ID, Environment: env, Reference: l.ID, Purpose: "AUTOMATE", Target: l.Resource.ID, TargetRevision: l.Resource.Revision, Capability: l.Capability, Entry: l.Entry, Field: "summary"}
			}
		}
	}
	return b, p
}

func (b *buildLab) installProviders(t *testing.T) {
	t.Helper()
	h := b.projectLab
	b.graph = graphService(t, h.roleLab)
	r := b.machines["build"]
	b.svc.Builders = []spec.Builder{{Space: b.space, Fingerprint: r.binding.Trusted.Fingerprint, User: "ci"}}
	b.svc.Freeze = r.svc.Freeze
	b.svc.Connect = r.svc.Connect
	b.svc.Use = h.service.RequireUse
	b.svc.Graph = b.graph
	if err := b.graph.Install(graphs.Provider{Spec: spec.Shell(), Handler: buildStep{b.svc}}, graphs.Provider{Spec: spec.Deploy(), Handler: deployStep{b.svc}}); err != nil {
		t.Fatal(err)
	}
	b.worker = work.NewWorker(h.bus)
	b.graph.Register(b.worker)
	b.svc.Register(b.worker)
	b.worker.OnError = func(err error) { t.Error(err) }
}

func (b *buildLab) profile(t *testing.T, p api.BuildProfile) api.BuildProfile {
	t.Helper()
	p.ProjectID = b.set.ProjectID
	p.Machine = b.uses["build"]
	if p.Timeout == 0 {
		p.Timeout = 30
	}
	in := api.BuildApply{Profile: p}
	if p.ID != "" {
		ticket, err := b.svc.ReviewBuild(b.actor, api.BuildReview{Profile: p})
		if err != nil {
			t.Fatal("review profile", err)
		}
		in.Token = ticket.Token
	}
	out, err := b.svc.ApplyBuild(b.actor, in)
	if err != nil {
		t.Fatal("apply profile", err)
	}
	return out
}

func buildNode(p api.BuildProfile, id string, inputs ...api.GraphInput) api.GraphNode {
	v := p.ID + "@" + strconv.FormatInt(p.Revision, 10)
	return api.GraphNode{ID: id, Type: "delivery.shell", Version: 1, Inputs: append([]api.GraphInput{{Name: "profile", Value: &v}}, inputs...)}
}
func (b *buildLab) run(t *testing.T, d api.GraphDraft, values ...api.GraphValue) api.RunDetail {
	t.Helper()
	ref := publishGraph(t, b.graph, b.actor, d)
	run, err := b.graph.Start(b.actor, api.StartGraph{GraphRef: ref, Entry: "entry", Key: rand.Text(), Inputs: values})
	if err != nil {
		t.Fatal("run", err)
	}
	for i := 0; i < 10; i++ {
		if d.Nodes[1].Type == "engine.parallel" {
			var pair sync.WaitGroup
			for range 2 {
				pair.Go(func() { b.worker.Cycle(t.Context()) })
			}
			pair.Wait()
		} else {
			b.worker.Cycle(t.Context())
		}
		out, err := b.graph.Progress(b.actor, api.RunRef{ID: run.ID})
		if err != nil {
			t.Fatal("progress", err)
		}
		if out.Run.Status != "running" {
			return out
		}
	}
	t.Fatal("run did not finish")
	return api.RunDetail{}
}

func TestOptInP4Build(t *testing.T) {
	b := newBuildLab(t, []string{"build"})
	lock, err := b.svc.Lock(b.actor, api.RepoRef{ProjectID: b.set.ProjectID, Revision: 1})
	if err != nil {
		t.Fatal(err)
	}
	commitSource(t, b.dir, "second")
	// A later environment registration must not silently force a fresh fetch
	// of the second commit. Both branches below must still read "first".
	detail, err := b.service.Detail(b.ctx, api.ProjectRef{ID: b.set.ProjectID})
	if err != nil {
		t.Fatal(err)
	}
	b.changeProject(t, api.ProjectChange{Action: "environment", Name: "Canary", ProjectID: b.set.ProjectID, Revision: detail.Project.Revision})
	p := b.profile(t, api.BuildProfile{Name: "两路", Script: `test "$(cat "$MATRESTRA_REPO_APP_DIR/demo.txt")" = first
test "$MATRESTRA_WORKSPACE" = "$PWD"
test -n "$MATRESTRA_TASK_ID"
test "$MATRESTRA_SOURCE" = MANUAL
test "$MATRESTRA_PARAM_count" = 0
test "$MATRESTRA_PARAM_debug" = false
test "$MATRESTRA_PARAM_note" = ""
grep -Fq '"suites":["unit","e2e"]' "$MATRESTRA_MANIFEST"
printf '%s:%s\n' password hidden
printf '%s' "$MATRESTRA_STEP_ID" >"$MATRESTRA_OUTPUT"`})
	src := api.GraphInput{Name: "repository", From: "entry", Port: "src"}
	d := graphSequence(api.GraphNode{ID: "fork", Type: "engine.parallel", Version: 1})
	d.Nodes[0].Parameters = []api.GraphPort{{Name: "src", Kind: "repository", Required: true}, {Name: "count", Kind: "integer"}, {Name: "note", Kind: "text"}, {Name: "debug", Kind: "boolean"}, {Name: "suites", Kind: "multi", Options: []string{"unit", "e2e"}, Limit: 2}}
	d.Nodes = d.Nodes[:2]
	d.Edges = d.Edges[:1]
	for _, id := range []string{"left", "right"} {
		d.Nodes = append(d.Nodes, buildNode(p, id, src), api.GraphNode{ID: id + "End", Version: 1, Type: "engine.end", Outputs: []api.GraphPort{{Name: "result", Kind: "text", Required: true}}, Inputs: []api.GraphInput{{Name: "result", From: id, Port: "value"}}})
		d.Edges = append(d.Edges, api.GraphEdge{From: "fork", To: id}, api.GraphEdge{From: id, To: id + "End"})
	}
	run := b.run(t, d, api.GraphValue{Name: "src", Value: lock.ID}, api.GraphValue{Name: "note", Value: ""}, api.GraphValue{Name: "count", Value: "0"}, api.GraphValue{Name: "debug", Value: "false"}, api.GraphValue{Name: "suites", Value: `["unit","e2e"]`})
	list, err := b.svc.Builds(b.actor, api.ProjectRef{ID: p.ProjectID})
	if err != nil || run.Run.Status != "success" || len(list.Recent) != 2 {
		t.Fatal(run, list.Recent, err)
	}
	for _, v := range list.Recent {
		if v.Step != v.Output || v.Repository != lock.ID || strings.TrimSpace(v.Log) != "[已脱敏]" || v.RunID != run.Run.ID {
			t.Fatal(v)
		}
	}
	t.Log("parallel outputs", run.Run.ID, lock.Pins[0].Commit)
	old := p
	p.Script = `cat "$MATRESTRA_SECRET_FILE"
cat "$MATRESTRA_SECRET_FILE" >"$MATRESTRA_OUTPUT"`
	p = b.profile(t, p)
	if v := b.run(t, graphSequence(buildNode(old, "old"))); v.Run.Status == "success" {
		t.Fatal("stale profile")
	}
	x := &sshLab{roleLab: b.roleLab, actor: b.actor, user: b.user, secrets: b.secrets}
	x.changeSecret(t, api.VaultChange{Action: "create", Name: "测试输入", Purpose: "delivery"}, rand.Text())
	x.changeSecret(t, api.VaultChange{Action: "attach", Kind: "job", Target: "build." + p.ID, MemberID: b.user.ID}, "")
	ref := x.credential.ID + "@1"
	sensitive := b.run(t, graphSequence(buildNode(p, "private", api.GraphInput{Name: "credential", Value: &ref})))
	page, err := b.svc.Builds(b.actor, api.ProjectRef{ID: p.ProjectID})
	if err != nil || sensitive.Run.Status != "success" || len(page.Recent) != 3 {
		t.Fatal(sensitive.Run.Status, err)
	}
	for _, v := range page.Recent {
		if v.Step == "private" && (v.Log != "" || v.Output != "") {
			t.Fatal("credential escaped")
		}
	}
	p.Script = "sleep 4"
	p.Timeout = 1
	p = b.profile(t, p)
	if v := b.run(t, graphSequence(buildNode(p, "timeout"))); v.Run.Status == "success" || v.Steps[1].Status != "timeout" {
		t.Fatal(v)
	}
	p.Script = "password=placeholder"
	if _, err := b.svc.ReviewBuild(b.actor, api.BuildReview{Profile: p}); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("plaintext", err)
	}
}

func (b *buildLab) products(t *testing.T, p api.BuildProfile) []api.Artifact {
	t.Helper()
	lock, err := b.svc.Lock(b.actor, api.RepoRef{ProjectID: b.set.ProjectID, Revision: b.set.Revision})
	if err != nil {
		t.Fatal(err)
	}
	return b.productsFromLock(t, p, lock)
}

func (b *buildLab) productsFromLock(t *testing.T, p api.BuildProfile, lock api.RepoLock) []api.Artifact {
	t.Helper()
	d := graphSequence(buildNode(p, "make", api.GraphInput{Name: "repository", Value: &lock.ID}))
	aliases := spec.OutputAliases(p)
	for _, item := range p.Products {
		key := api.ProductPort(item.Name)
		switch item.Name {
		case aliases.Artifact:
			key = "artifact"
		case aliases.Secondary:
			key = "secondary"
		}
		d.Nodes[2].Outputs = append(d.Nodes[2].Outputs, api.GraphPort{Name: key, Kind: "artifact", Required: true})
		d.Nodes[2].Inputs = append(d.Nodes[2].Inputs, api.GraphInput{Name: key, From: "make", Port: key})
	}
	run := b.run(t, d)
	if run.Run.Status != "success" || len(run.Steps[2].Outputs) != len(p.Products) {
		t.Fatal(run)
	}
	var items []api.Artifact
	for _, v := range run.Steps[2].Outputs {
		ref := api.ArtifactRef{ProjectID: p.ProjectID, ID: v.Value}
		entry, err := b.svc.Verify(b.actor, ref)
		if err != nil || !entry.Valid || !entry.Retained || len(entry.Checks) != 2 || entry.Pins[0].Commit != lock.Pins[0].Commit || entry.InputDigest != run.Run.InputDigest {
			t.Fatal(entry, err)
		}
		items = append(items, entry.Artifact)
	}
	return items
}
func TestOptInP4Artifacts(t *testing.T) {
	b := newBuildLab(t, []string{"build"}, "delivery.artifacts")
	products := []api.BuildProduct{{Name: "app", Path: "app.bin", Kind: "file"}, {Name: "info", Path: "info.txt", Kind: "file"}}
	p := b.profile(t, api.BuildProfile{Name: "文件产物", Products: products, Script: `cp src/demo.txt app.bin
printf '%s' info >info.txt`})
	files := b.products(t, p)
	if files[0].Digest != gitstore.Digest([]byte("first")) || files[1].Digest != gitstore.Digest([]byte("info")) {
		t.Fatal(files)
	}
	t.Log("two originals", files[0].RunID, files[0].Digest, files[1].Digest)
	p.Products = []api.BuildProduct{{Name: "site", Path: "dist", Kind: "directory"}}
	p.Script = `mkdir -p dist/empty
cp src/demo.txt dist/index
chmod +x dist/index`
	site := b.profile(t, p)
	// Replacing both names must invalidate the previous positional binding.
	// The next graph deliberately chooses the new directory by name.
	stale, err := b.graph.Preview(b.actor, api.SaveGraph{Draft: namedBuildPlan(site, "artifact")})
	if err != nil || stale.Plan != nil || len(stale.Issues) != 1 || stale.Issues[0].Node != "end" || stale.Issues[0].Field != "inputs.selected0" {
		t.Fatal("rebound old alias", err, stale.Issues)
	}
	tree := b.products(t, site)
	if tree[0].Entries != 2 || tree[0].Bytes != 5 {
		t.Fatal(tree)
	}
	bad := b.profile(t, api.BuildProfile{Name: "拒绝链接", Products: products, Script: "touch app.bin; ln -s /etc/hosts info.txt"})
	if r := b.run(t, graphSequence(buildNode(bad, "links"))); r.Run.Status == "success" {
		t.Fatal(r.Run)
	}
	page, err := b.svc.Artifacts(b.actor, api.ArtifactQuery{ProjectID: b.set.ProjectID})
	if err != nil || len(page.Items) != 3 {
		t.Fatal("partial registration", err, len(page.Items))
	}
	b.reuseDirectory(t, tree[0], files[0])
}

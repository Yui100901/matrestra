//go:build delivery || complete

package host

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	deliveryhttp "github.com/Yui100901/matrestra/internal/modules/delivery/http"
	relay "github.com/Yui100901/matrestra/internal/modules/delivery/runner"
	graphs "github.com/Yui100901/matrestra/internal/modules/engine/app"
	engine "github.com/Yui100901/matrestra/internal/modules/engine/domain"
	enginehttp "github.com/Yui100901/matrestra/internal/modules/engine/http"
	"github.com/Yui100901/matrestra/internal/modules/iam/app"
	iamhttp "github.com/Yui100901/matrestra/internal/modules/iam/http"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/app"
	nodeshttp "github.com/Yui100901/matrestra/internal/modules/nodes/http"
	projectshttp "github.com/Yui100901/matrestra/internal/modules/projects/http"
	sshapp "github.com/Yui100901/matrestra/internal/modules/ssh/app"
	sshhttp "github.com/Yui100901/matrestra/internal/modules/ssh/http"
	sshexec "github.com/Yui100901/matrestra/internal/platform/remote"
)

// Exercise the real authorization, engine job IDs and browser reads without
// running a shell. Write only a known fixture log for the failed worker.
type releaseBuild struct {
	buildStep
	profile api.BuildProfile
}

func (b releaseBuild) Execute(ctx context.Context, op graphs.Operation) (engine.Result, error) {
	p := b.profile
	now := b.service.Bus.Now().UnixMilli()
	r := api.BuildResult{ID: op.Job.ID, ProjectID: p.ProjectID, ProfileID: p.ID, ProfileRevision: p.Revision, NodeID: p.Machine.Target, GraphID: op.Run.GraphID, Version: op.Run.Version, RunID: op.Run.ID, Step: op.Step, Iteration: op.Iteration, Actor: op.Actor.Member, Status: "failed", StartedAt: now, FinishedAt: now, Exit: 2, Log: "fixture compiler error"}
	raw, err := json.Marshal(r)
	if err != nil {
		return engine.Result{}, err
	}
	err = b.service.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO delivery_builds(space_id,project_id,id,started_at,status,result,updated_at) VALUES(?,?,?,?,?,?,?)", op.Actor.Space, p.ProjectID, r.ID, now, r.Status, raw, now)
		return err
	})
	return buildOutcome(r, err)
}

func serviceReleaseConsole(t *testing.T, tag string) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	h := newTransfers(t, "test", "delivery.configure", "delivery.build", "engine.read", "engine.create", "engine.edit", "engine.publish", "engine.run", "projects.manage", "projects.automate", "catalog.read", "nodes.read", "nodes.groups", "ssh.use", "ssh.read", "vault.use")
	if err := h.s.ConfigureAuthenticator(h.keyFor(t, app.AuthenticatorKey)); err != nil {
		t.Fatal(err)
	}
	project := h.target.ProjectID
	p := h.changeProject(t, api.ProjectChange{Action: "environment", ProjectID: project, Revision: 1, Name: "测试环境"})
	detail, err := h.service.Detail(h.actor, api.ProjectRef{ID: project})
	if err != nil || len(detail.Environments) != 1 {
		t.Fatal(detail, err)
	}
	env := detail.Environments[0].ID
	h.changeProject(t, api.ProjectChange{Action: "environment", ProjectID: project, Revision: p.Revision, Name: "空环境"})
	c := h.target.DeployConfig
	c.Machine, _ = referenceMachine(t, h, env)
	c.ID, c.Revision, c.Name, c.Service, c.Machine.Environment = "", 0, "验证服务", "verify", env
	h.target, err = h.svc.ApplyTarget(h.actor, api.TargetApply{Config: c})
	if err != nil {
		t.Fatal("target", err)
	}
	h.svc.Builders = []domain.Builder{{Space: h.space, User: "ci", Fingerprint: h.target.Fingerprint}}
	profile, err := h.svc.ApplyBuild(h.actor, api.BuildApply{Profile: api.BuildProfile{Machine: c.Machine, ProjectID: project, Name: "编译", Timeout: 60, Script: "exit 2"}})
	if err != nil {
		t.Fatal("profile", err)
	}
	g := graphService(t, h.roleLab)
	g.CheckProject = h.service.CheckGraphProject
	g.CheckServiceStart = h.svc.CheckServiceStart
	h.service.MatchServices = h.svc.MatchServices
	h.service.DeliveryCards = h.svc.ProjectCards
	h.svc.Graph = g
	if err := g.Install(graphs.Provider{Spec: domain.Shell(), Handler: releaseBuild{buildStep{h.svc}, profile}}, graphs.Provider{Spec: domain.Deploy(), Handler: deployStep{h.svc}}); err != nil {
		t.Fatal(err)
	}
	g.Register(h.worker)
	h.worker.OnError = func(err error) { t.Error(err) }
	active := h.enqueue(t)
	h.worker.Cycle(ctx)
	h.now = h.now.Add(time.Second)
	h.svc.Transfer = func(session sshexec.Session, r relay.Transfer) (relay.Receipt, error) {
		reply, err := h.remote(session, r)
		if r.Action == "stage" {
			reply.State = "aborted"
		}
		return reply, err
	}
	publish := func(name string, d api.GraphDraft, inputs ...api.GraphValue) {
		t.Helper()
		saved, err := g.Save(h.actor, api.SaveGraph{Name: name, ProjectID: project, Draft: d})
		if err != nil {
			t.Fatal("save", err)
		}
		preview, err := g.Preview(h.actor, api.SaveGraph{ID: saved.ID, Revision: saved.Revision, Name: saved.Name, Draft: d})
		if err != nil || preview.Plan == nil {
			t.Fatal("preview", preview.Issues, err)
		}
		version, err := g.Publish(h.actor, api.PublishGraph{ID: saved.ID, Revision: saved.Revision, Digest: preview.Plan.Digest})
		if err != nil {
			t.Fatal("publish", err)
		}
		_, err = g.Start(h.actor, api.StartGraph{GraphRef: api.GraphRef{ID: saved.ID, Version: version.Version}, Key: rand.Text(), Entry: "entry", Inputs: inputs})
		if err != nil {
			t.Fatal("start", err)
		}
		for range 8 {
			h.worker.Cycle(ctx)
		}
	}
	serviceGraph := deploymentChain(h.target)
	serviceGraph.Nodes[0].Label = "验证服务发布"
	serviceGraph.Nodes = append([]api.GraphNode{
		{ID: "unrelated", Label: "另一路", Type: "engine.start", Version: 1, Sources: []string{"MANUAL"}},
		{ID: "unrelated_end", Type: "engine.end", Version: 1},
	}, serviceGraph.Nodes...)
	serviceGraph.Edges = append(serviceGraph.Edges, api.GraphEdge{From: "unrelated", To: "unrelated_end"})
	publish("部署", serviceGraph, api.GraphValue{Name: "file", Value: h.file.ID})
	publish("编译", graphSequence(buildNode(profile, "compile")))
	for _, name := range []string{"web_dist", "other_dist"} {
		_, err := h.svc.ApplyProductDefinition(h.actor, api.ProductDefinition{ProjectID: project, Product: api.BuildProduct{Name: name, Kind: "directory", Path: "dist/" + name}})
		if err != nil {
			t.Fatal("product", err)
		}
	}
	_, err = h.svc.ApplyProjectService(h.actor, api.ProjectServiceChange{ProjectService: api.ProjectService{
		ProjectID: project, Name: c.Name, Service: c.Service, Products: []string{"web_dist"},
		Addresses: []api.ProjectServiceAddress{{Name: "站点", URL: "https://portal.example.test/"}},
	}})
	if err != nil {
		t.Fatal("project service", err)
	}
	page, err := h.svc.Overview(h.actor, api.DeliveryOverviewQuery{ProjectID: project, Environment: env})
	if err != nil || len(page.Builds) != 1 || page.Builds[0].Run == nil || len(page.Deployments) != 2 || page.Deployments[0].Run == nil {
		t.Fatal("handoff", page, err)
	}
	r := router(func() bool { return true })
	mountIdentity(ctx, r, h.s, h.Manager, nil)
	protected := r.With(iamhttp.Protect(h.s))
	projectshttp.Mount(protected, h.service)
	nodeshttp.Mount(protected, nodeService(h.roleLab))
	sshhttp.Mount(protected, &sshapp.Service{Runtime: h.runtime(), Resolve: nodes.Resolve, Inventory: nodes.Inventory, Vault: h.secrets})
	deliveryhttp.Mount(protected, h.svc)
	enginehttp.Mount(protected, g)
	dir := filepath.Join("..", "..", "web")
	root, err := mountConsole(r, filepath.Join(dir, "dist-"+tag))
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	srv := httptest.NewServer(r)
	defer srv.Close()
	cmd := exec.CommandContext(ctx, "node", "tests/service-release.mjs")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "TEST_RELEASE_URL="+srv.URL, "TEST_RELEASE_LOGIN="+operatorProof().Password, "TEST_RELEASE_PROJECT="+project, "TEST_RELEASE_ENV="+env, "TEST_RELEASE_ACTIVE="+active.ID, "TEST_RELEASE_BUILD="+page.Builds[0].ID, "TEST_RELEASE_DEPLOY="+page.Deployments[0].ID)
	cmd.Env = append(cmd.Env, "TEST_RELEASE_SERVER="+c.Machine.Target, "TEST_RELEASE_TARGET="+h.target.ID)
	if data, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("service release %s: %v\n%s", tag, err, data)
	}
	if h.sends != 2 || h.switches != 1 {
		t.Fatal("release view executed a deployment", h.sends, h.switches)
	}
}

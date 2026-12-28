//go:build delivery || complete

package host

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	deliveryhttp "github.com/Yui100901/matrestra/internal/modules/delivery/http"
	graphs "github.com/Yui100901/matrestra/internal/modules/engine/app"
	enginehttp "github.com/Yui100901/matrestra/internal/modules/engine/http"
	"github.com/Yui100901/matrestra/internal/modules/iam/app"
	iamhttp "github.com/Yui100901/matrestra/internal/modules/iam/http"
	projectshttp "github.com/Yui100901/matrestra/internal/modules/projects/http"
)

// Run alongside TestReleaseConsole on both assembled consoles. The worker is
// paused after losing a stage receipt. Only a graph start drives the worker.
func deliverySavesConsole(t *testing.T, tag string) {
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Minute)
	defer cancel()
	h := newTransfers(t, "test", "delivery.configure", "delivery.build", "delivery.trigger", "delivery.migrate", "delivery.prune", "engine.read", "engine.create", "engine.edit", "engine.publish", "engine.run", "projects.manage", "projects.automate", "catalog.read", "nodes.read", "ssh.use", "ssh.read", "vault.use")
	if err := h.s.InstallRoot(ctx, operatorProof().Password, true); err != nil {
		t.Fatal(err)
	}
	if err := h.s.ConfigureAuthenticator(h.keyFor(t, app.AuthenticatorKey)); err != nil {
		t.Fatal(err)
	}
	actor := mustLogin(t, h.s, "east", "root", operatorProof().Password)
	inventory := nodeService(h.roleLab)
	def := sampleType("测试服务器")
	def.Kind = "server"
	ty, err := inventory.Publish(actor, api.PublishNodeType{Definition: def})
	if err != nil {
		t.Fatal(err)
	}
	machine, err := inventory.Save(actor, api.SaveNode{Change: api.NodeChange{Action: "create", Name: "测试主机", TypeID: ty.ID, Version: ty.Version, Endpoints: []api.NodeEndpoint{}}})
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	for _, name := range []string{"成员", "成员已绑定", "管理员", "管理员已绑定", "回执核对"} {
		c := h.workspace(t, name)
		c.Target, c.TargetRevision, c.Entry, c.Fields = machine.ID, machine.Revision, "delivery", []string{"summary"}
		ids = append(ids, h.changeProject(t, c).ID)
	}
	g := graphService(t, h.roleLab)
	g.CheckProject = h.service.CheckGraphProject
	if err := g.Install(graphs.Provider{Spec: domain.Shell(), Handler: buildStep{h.svc}}, graphs.Provider{Spec: domain.Deploy(), Handler: deployStep{h.svc}}); err != nil {
		t.Fatal(err)
	}
	g.Register(h.worker)
	h.svc.Graph = g
	h.svc.Use = h.service.RequireUse
	h.svc.Builders = []domain.Builder{{Space: h.space, User: "ci", Fingerprint: h.target.Fingerprint}}
	// One real project reference and one interrupted journal entry exercise
	// the direct bookmark and the history-list reconciliation path together.
	h.set.ProjectID = ids[4]
	detail, err := h.service.Detail(h.actor, api.ProjectRef{ID: ids[4]})
	if err != nil || len(detail.References) != 1 {
		t.Fatal("server link", err)
	}
	link := detail.References[0]
	m := api.ProjectUse{ProjectID: ids[4], Environment: link.Environment, Reference: link.ID, Target: link.Resource.ID, TargetRevision: link.Resource.Revision, Capability: link.Capability, Entry: link.Entry, Purpose: "AUTOMATE", Field: "summary"}
	h.target, err = h.svc.ApplyTarget(h.actor, api.TargetApply{Config: api.DeployConfig{ProjectID: ids[4], Machine: m, Name: "回执核对", Service: "interrupted"}})
	if err != nil {
		t.Fatal(err)
	}
	h.file = h.seedArtifact(t, h.space, 0)
	interrupted := h.loseReceipt(t, "stage")
	h.bus.Now = time.Now
	h.set.ProjectID = ids[1]
	old := h.seedArtifact(t, h.space, 31)
	batch := h.seedArtifact(t, h.space, 44)
	fresh := h.seedArtifactData(t, h.space, 0, []byte("release"))
	r := router(func() bool { return true })
	mountIdentity(ctx, r, h.s, h.Manager, nil)
	protected := r.With(iamhttp.Protect(h.s))
	projectshttp.Mount(protected, h.service)
	deliveryhttp.Mount(protected, h.svc)
	enginehttp.Mount(protected, g)
	dir := filepath.Join("..", "..", "web")
	root, err := mountConsole(r, filepath.Join(dir, "dist-"+tag))
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.ServeHTTP(w, req)
		if req.URL.Path == api.Path("graphStart") && req.Method == http.MethodPost {
			for range 8 {
				h.worker.Cycle(ctx)
			}
		}
	}))
	defer srv.Close()
	cmd := exec.CommandContext(ctx, "node", "tests/delivery-saves.mjs")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "TEST_DELIVERY_URL="+srv.URL, "TEST_DELIVERY_LOGIN="+operatorProof().Password, "TEST_DELIVERY_PROJECTS="+strings.Join(ids, ","), "TEST_DELIVERY_OLD="+old.ID, "TEST_DELIVERY_BATCH="+batch.ID, "TEST_DELIVERY_FRESH="+fresh.ID, "TEST_DELIVERY_INTERRUPTED="+interrupted.ID)
	if data, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("delivery saves %s: %v\n%s", tag, err, data)
	}
	for _, check := range []struct {
		query string
		want  int
	}{
		{"SELECT count(*) FROM delivery_builds", 0},
		{"SELECT count(*) FROM delivery_locks", 0},
		{"SELECT count(*) FROM delivery_deployments", 2},
		{"SELECT count(*) FROM delivery_hooks WHERE next_at<>0 OR json_extract(CAST(snapshot AS TEXT),'$.Config.enabled')=1", 0},
		{"SELECT count(*) FROM delivery_hooks", 8}, // Each project saves a webhook and a poll.
		{"SELECT count(*) FROM delivery_hooks WHERE json_extract(CAST(snapshot AS TEXT),'$.Config.buildOnFirstObservation')=1", 4},
		{"SELECT count(*) FROM delivery_migrations", 4},
		{"SELECT count(*) FROM delivery_profiles WHERE revision=1", 5},
		{"SELECT count(*) FROM delivery_targets WHERE revision=1", 6},
		{"SELECT count(*) FROM delivery_artifacts", 3},
	} {
		var got int
		if err := h.db.Read().QueryRowContext(ctx, check.query).Scan(&got); err != nil || got != check.want {
			t.Fatal(check.query, got, check.want, err)
		}
	}
	if h.sends != 2 || h.switches != 1 {
		t.Fatal("expected one confirmed transfer and activation", h.sends, h.switches)
	}
}

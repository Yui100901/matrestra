//go:build delivery || complete

package host

import (
	"context"
	"database/sql"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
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

// Real project roles and links, a local git fixture and a simulated SSH
// identity. No worker is running and no endpoint can reach a remote machine.
func graphResourcesConsole(t *testing.T, tag string) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	h := newTransfers(t, "test", "delivery.configure", "delivery.build", "engine.read", "engine.create", "engine.edit", "engine.publish", "engine.run", "engine.rules",
		"projects.manage", "projects.automate", "catalog.read", "nodes.read", "ssh.use", "ssh.read", "vault.use")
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
	c := h.workspace(t, "本地发布")
	c.Target, c.TargetRevision, c.Entry, c.Fields = machine.ID, machine.Revision, "delivery", []string{"summary"}
	id := h.changeProject(t, c).ID
	g := graphService(t, h.roleLab)
	g.CheckProject = h.service.CheckGraphProject
	g.CheckArtifact = h.svc.CheckGraphArtifact
	g.ArtifactSource = h.svc.ArtifactSource
	g.CheckFanout = h.svc.CheckFanout
	if err := g.Install(graphs.Provider{Spec: domain.Shell(), Handler: buildStep{h.svc}}, graphs.Provider{Spec: domain.Deploy(), Handler: deployStep{h.svc}}); err != nil {
		t.Fatal(err)
	}
	h.svc.Graph = g
	h.svc.Use = h.service.RequireUse
	h.svc.Builders = []domain.Builder{{Space: h.space, User: "ci", Fingerprint: h.target.Fingerprint}}
	h.bus.Now = time.Now
	h.set.ProjectID = id
	artifact := h.seedArtifact(t, h.space, 0)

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
	srv := httptest.NewServer(r)
	defer srv.Close()
	cmd := exec.CommandContext(ctx, "node", "tests/graph-resources-live.mjs")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "TEST_GRAPH_URL="+srv.URL, "TEST_GRAPH_LOGIN="+operatorProof().Password, "TEST_GRAPH_PROJECT="+id,
		"TEST_GRAPH_ARTIFACT="+artifact.ID)
	data, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("graph resources %s: %v\n%s", tag, err, data)
	}
	if err := h.db.View(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var runs, enabled int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM engine_runs WHERE space_id=?", h.space).Scan(&runs); err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM engine_rules WHERE space_id=? AND enabled=1", h.space).Scan(&enabled); err != nil {
			return err
		}
		if runs != 0 || enabled != 0 || h.sends != 0 || h.switches != 0 {
			t.Error("editing ran a deployment")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	t.Log(string(data))
}

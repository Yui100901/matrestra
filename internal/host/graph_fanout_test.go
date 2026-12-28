//go:build delivery || containers || complete

package host

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/modules/delivery/gitstore"
	graphs "github.com/Yui100901/matrestra/internal/modules/engine/app"
	engine "github.com/Yui100901/matrestra/internal/modules/engine/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

const distributionKey = "087ea970-aa6a-46b2-a1bb-63dc1b857e88"

func fanoutFixture(t *testing.T) (*transferLab, *graphs.Service, api.FanoutSpec) {
	t.Helper()
	h := newTransfers(t, "test", "projects.manage", "delivery.configure", "delivery.build", "engine.create", "engine.edit", "engine.publish", "engine.read", "engine.run", "engine.rules")
	g := graphService(t, h.roleLab)
	g.CheckProject = h.service.CheckGraphProject
	g.CheckArtifact = h.svc.CheckGraphArtifact
	g.ArtifactSource = h.svc.ArtifactSource
	g.CheckFanout = h.svc.CheckFanout
	h.svc.Graph = g
	if err := g.Install(graphs.Provider{Spec: domain.Shell(), Handler: simulatedFanoutBuild{buildStep{h.svc}, h}}, graphs.Provider{Spec: domain.Deploy(), Handler: deployStep{h.svc}}); err != nil {
		t.Fatal(err)
	}
	h.svc.Builders = []domain.Builder{{Space: h.space, User: "ci", Fingerprint: h.target.Fingerprint}}
	products := []api.BuildProduct{{Name: "app", Kind: "file", Path: "app"}, {Name: "site", Kind: "directory", Path: "dist"}}
	profile, err := h.svc.ApplyBuild(h.actor, api.BuildApply{Profile: api.BuildProfile{ProjectID: h.file.ProjectID, Machine: h.target.Machine, Name: "build", Products: products, Script: "printf test", Timeout: 60}})
	if err != nil {
		t.Fatal(err)
	}
	other := h.target.DeployConfig
	other.ID, other.Revision, other.Service = "", 0, "web"
	dst, err := h.svc.ApplyTarget(h.actor, api.TargetApply{Config: other})
	if err != nil {
		t.Fatal(err)
	}
	return h, g, api.FanoutSpec{ProjectID: h.file.ProjectID, Profile: profile.ID + "@1", Name: "Build both", Routes: []api.FanoutRoute{
		{Name: "Program", Product: products[0], Targets: []string{h.target.ID + "@1"}, Batch: 1},
		{Name: "Site", Product: products[1], Targets: []string{dst.ID + "@1"}, Batch: 1},
	}}
}

func publishFanout(t *testing.T, h *transferLab, g *graphs.Service, id string, draft api.GraphDraft, revision int64) {
	t.Helper()
	preview, err := g.Preview(h.actor, api.SaveGraph{ID: id, Revision: revision, Name: "template", Draft: draft})
	if err != nil || preview.Plan == nil {
		t.Fatal("template preview", preview.Issues, err)
	}
	if _, err := g.Publish(h.actor, api.PublishGraph{ID: id, Revision: revision, Digest: preview.Plan.Digest}); err != nil {
		t.Fatal(err)
	}
}

func TestGraphFanoutStagesIndependentRules(t *testing.T) {
	h, g, v := fanoutFixture(t)
	ctx := h.actor
	preview, err := g.FanoutPreview(ctx, v)
	if err != nil || len(preview.Deploy) != 2 || len(preview.Digest) != 64 {
		t.Fatal(preview, err)
	}
	number := func(query string, want int) {
		t.Helper()
		var n int
		if err := h.db.Read().QueryRow(query, h.space).Scan(&n); err != nil || n != want {
			t.Fatal(query, n, want, err)
		}
	}
	const graphsCount = "SELECT count(*) FROM engine_graphs WHERE space_id=?"
	const rulesCount = "SELECT count(*) FROM engine_rules WHERE space_id=?"
	const runsCount = "SELECT count(*) FROM engine_runs WHERE space_id=?"
	number(graphsCount, 0)
	request := api.FanoutCreate{Spec: v, Digest: preview.Digest, RequestID: distributionKey}
	created, err := g.FanoutCreate(ctx, request)
	if err != nil || len(created.Deploy) != 2 || created.Build == created.Deploy[0] || created.Deploy[0] == created.Deploy[1] {
		t.Fatal(created, err)
	}
	if _, err = g.FanoutCreate(ctx, request); !errors.Is(err, access.ErrConflict) {
		t.Fatal("duplicate template", err)
	}
	number(graphsCount, 3)
	number("SELECT count(*) FROM engine_versions WHERE space_id=?", 0)
	number(rulesCount, 0)
	number(runsCount, 0)
	links := func() []api.FanoutLink {
		t.Helper()
		x, err := g.FanoutLinks(ctx, api.ProjectRef{ID: v.ProjectID})
		if err != nil || len(x) != 2 {
			t.Fatal(x, err)
		}
		return x
	}
	if rows := links(); rows[0].State != "draft" || rows[1].Rule != nil {
		t.Fatal(rows)
	}
	publishFanout(t, h, g, created.Build, preview.Build, 1)
	if rows := links(); rows[0].State != "draft" || rows[0].Rule != nil {
		t.Fatal(rows)
	}
	for i, id := range created.Deploy {
		publishFanout(t, h, g, id, preview.Deploy[i], 1)
	}
	rows := links()
	if rows[0].State != "ready" || rows[0].Rule == nil || rows[1].Rule == nil {
		t.Fatal(rows)
	}
	number(rulesCount, 0)
	apply := api.RuleApply{Fanout: true, Change: api.RuleChange{Action: "publish", Spec: *rows[0].Rule}}
	bad := apply
	bad.Change.Spec.Artifact = &api.ArtifactBinding{End: "end", Output: api.ProductPort("site"), Parameter: "artifact"}
	if _, err = g.RuleApply(ctx, bad); err == nil {
		t.Fatal("wrong artifact binding")
	}
	bad = apply
	bad.Change.Action = "enable"
	if _, err = g.RuleApply(ctx, bad); err == nil {
		t.Fatal("fanout enabled a rule")
	}
	_, reader, _ := h.operator(t, "reader", "projects.read", "delivery.read", "delivery.artifacts", "engine.read")
	limited, err := g.FanoutLinks(reader, api.ProjectRef{ID: v.ProjectID})
	if err != nil || len(limited) != 2 || limited[0].Rule != nil || limited[0].State != "restricted" {
		t.Fatal(limited, err)
	}
	if _, err := g.RuleApply(reader, apply); err == nil {
		t.Fatal("reader saved a rule")
	}
	use := h.svc.Use
	h.svc.Use = func(context.Context, *sql.Tx, access.Subject, api.ProjectUse) error { return access.ErrDenied }
	if _, err := g.RuleApply(ctx, apply); err == nil {
		t.Fatal("machine revoked")
	}
	h.svc.Use = use
	stored, err := g.RuleApply(ctx, apply)
	if err != nil || stored.Enabled || stored.Spec.Upstream.ID != created.Build || stored.Spec.GraphID != created.Deploy[0] || stored.Spec.Artifact.Output != api.ProductPort("app") {
		t.Fatal(stored, err)
	}
	if _, err := g.RuleApply(ctx, apply); !errors.Is(err, access.ErrConflict) {
		t.Fatal("duplicate rule", err)
	}
	if list := links(); list[0].State != "configured" || list[0].Rule != nil || list[1].State != "ready" {
		t.Fatal(list)
	}
	changed := preview.Deploy[1]
	changed.Nodes[1].Inputs[1].Value = &v.Routes[0].Targets[0]
	if _, err := g.Save(ctx, api.SaveGraph{ID: created.Deploy[1], Name: "changed", Revision: 1, Draft: changed}); err != nil {
		t.Fatal(err)
	}
	if list := links(); list[1].State != "unpublished" || list[1].Rule != nil {
		t.Fatal(list)
	}
	apply.Change.Spec = *rows[1].Rule
	if _, err := g.RuleApply(ctx, apply); err == nil {
		t.Fatal("unpublished draft accepted")
	}
	publishFanout(t, h, g, created.Deploy[1], changed, 2)
	if list := links(); list[1].State != "changed" || list[1].Rule != nil {
		t.Fatal(list)
	}
	if _, err := g.RuleApply(ctx, apply); err == nil {
		t.Fatal("new publication was substituted")
	}
	number(rulesCount, 1)
	number("SELECT count(*) FROM engine_rules WHERE space_id=? AND enabled=1", 0)
	number(runsCount, 0)
	candidates, err := g.ArtifactInputs(ctx, h.file)
	if err != nil || len(candidates.Items) != 1 || candidates.Items[0].ID != created.Deploy[0] {
		t.Fatal("manual path", candidates, err)
	}
	if h.sends+h.switches != 0 {
		t.Fatal("template modified hosts")
	}
}

func TestGraphFanoutChecksEveryPinBeforeWriting(t *testing.T) {
	h, g, v := fanoutFixture(t)
	ctx := h.actor
	preview, err := g.FanoutPreview(ctx, v)
	if err != nil {
		t.Fatal(err)
	}
	request := api.FanoutCreate{Spec: v, Digest: preview.Digest, RequestID: distributionKey}
	for i, mutate := range []func(*api.FanoutSpec){
		func(p *api.FanoutSpec) { p.ProjectID = rand.Text() },
		func(p *api.FanoutSpec) { p.Name = "unexpected edit" },
		func(p *api.FanoutSpec) { p.Routes[1].Product.Path = "changed" },
		func(p *api.FanoutSpec) { p.Routes[1].Targets = []string{h.target.ID + "@2"} },
		func(p *api.FanoutSpec) { p.Routes[1].Targets = []string{h.target.ID + "@1"} },
		func(p *api.FanoutSpec) { p.Repository = true; p.LockID = rand.Text() },
		func(p *api.FanoutSpec) { p.Profile = rand.Text() + "@1" },
	} {
		next := request
		next.Spec.Routes = slices.Clone(v.Routes)
		mutate(&next.Spec)
		if result, err := g.FanoutCreate(ctx, next); err == nil || result.Build != "" {
			t.Fatal("bad mapping", i, result, err)
		}
	}
	_, reader, _ := h.operator(t, "reader", "projects.read", "delivery.read", "delivery.artifacts", "engine.read", "engine.create")
	if _, err := g.FanoutPreview(reader, v); !errors.Is(err, access.ErrDenied) {
		t.Fatal("non-manager", err)
	}
	old := h.svc.Use
	h.svc.Use = func(context.Context, *sql.Tx, access.Subject, api.ProjectUse) error { return access.ErrDenied }
	if _, err := g.FanoutCreate(ctx, request); err == nil {
		t.Fatal("lost target")
	}
	h.svc.Use = old
	var n int
	if err := h.db.Read().QueryRow("SELECT count(*) FROM engine_graphs WHERE space_id=?", h.space).Scan(&n); err != nil || n != 0 {
		t.Fatal("partial graph", n, err)
	}
}

// Keep the production graph and deployment authorizers. Only the builder
// receipt is synthesized. The transferLab remote is a local test double.
type simulatedFanoutBuild struct {
	buildStep
	h *transferLab
}

func (b simulatedFanoutBuild) Execute(ctx context.Context, op graphs.Operation) (engine.Result, error) {
	var ids []string
	err := b.h.db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		for i, product := range []api.BuildProduct{{Name: "app", Path: "app", Kind: "file"}, {Name: "site", Path: "dist", Kind: "directory"}} {
			data := []byte("test")
			content := domain.Content{Files: []domain.File{{Data: data}}, Digest: gitstore.Digest(data)}
			size := int64(len(data))
			if i == 1 {
				content = domain.Content{Files: []domain.File{}, Digest: gitstore.Digest([]byte("tree-v1\x00"))}
				size = 0
			}
			id := rand.Text()
			now := b.h.bus.Now().UnixMilli()
			item := api.Artifact{ID: id, BuildID: op.Job.ID, ProjectID: b.h.file.ProjectID, RunID: op.Run.ID, GraphID: op.Run.GraphID, Version: op.Run.Version, Product: product,
				Platform: "linux/amd64", Bytes: size, Entries: len(content.Files), Digest: content.Digest, Location: "delivery/" + id, CreatedAt: now}
			raw, _ := json.Marshal(item)
			blob, _ := json.Marshal(content)
			if _, err := tx.ExecContext(ctx, "INSERT INTO delivery_artifacts(space_id,project_id,id,build_id,created_at,digest,metadata,content) VALUES(?,?,?,?,?,?,?,?)", b.h.space, item.ProjectID, id, op.Job.ID, now, item.Digest, raw, blob); err != nil {
				return err
			}
			ids = append(ids, id)
		}
		return nil
	})
	if err != nil {
		return engine.Result{}, err
	}
	return buildOutcome(api.BuildResult{Status: "success", ID: op.Job.ID, ProductNames: []string{"app", "site"}, Artifacts: ids, Aliases: &api.BuildAliases{Artifact: "app", Secondary: "site"}}, nil)
}

func TestGraphFanoutOnlyEnabledRouteConsumesSuccessfulBuild(t *testing.T) {
	h, g, v := fanoutFixture(t)
	ctx := h.actor
	preview, err := g.FanoutPreview(ctx, v)
	if err != nil {
		t.Fatal(err)
	}
	created, err := g.FanoutCreate(ctx, api.FanoutCreate{Spec: v, Digest: preview.Digest, RequestID: distributionKey})
	if err != nil {
		t.Fatal(err)
	}
	publishFanout(t, h, g, created.Build, preview.Build, 1)
	for i, id := range created.Deploy {
		publishFanout(t, h, g, id, preview.Deploy[i], 1)
	}
	links, err := g.FanoutLinks(ctx, api.ProjectRef{ID: v.ProjectID})
	if err != nil || len(links) != 2 || links[0].Rule == nil {
		t.Fatal(links, err)
	}
	inactive, err := g.RuleApply(ctx, api.RuleApply{Fanout: true, Change: api.RuleChange{Action: "publish", Spec: *links[0].Rule}})
	if err != nil || inactive.Enabled {
		t.Fatal(inactive, err)
	}
	g.Register(h.worker)
	h.worker.OnError = func(err error) { t.Error(err) }
	runBuild := func() string {
		t.Helper()
		run, err := g.Start(ctx, api.StartGraph{GraphRef: links[0].Build, Entry: "start", Key: rand.Text()})
		if err != nil {
			t.Fatal(err)
		}
		for range 6 {
			h.worker.Cycle(ctx)
		}
		builds, err := g.History(ctx, links[0].Build)
		if err != nil || !slices.ContainsFunc(builds, func(v api.GraphRun) bool { return v.ID == run.ID && v.Status == "success" }) {
			t.Fatal(builds, err)
		}
		return run.ID
	}
	runBuild()
	if h.sends+h.switches != 0 {
		t.Fatal("disabled rule submitted a deployment")
	}
	rules := ruleLab{roleLab: h.roleLab, operatorCtx: ctx, binding: h.role, svc: g, space: h.space}
	active := rules.change(t, api.RuleChange{Action: "enable", RuleRef: inactive.RuleRef})
	if !active.Enabled {
		t.Fatal(active)
	}
	parent := runBuild()
	rows, err := g.History(ctx, links[0].Deploy)
	if err != nil || len(rows) != 1 || rows[0].Parent != parent || rows[0].Status != "success" || h.sends != 1 || h.switches != 1 {
		t.Fatal(rows, h.sends, h.switches, err)
	}
	other, err := g.History(ctx, links[1].Deploy)
	if err != nil || len(other) > 0 {
		t.Fatal("unrelated route started", other, err)
	}
}

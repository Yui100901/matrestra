//go:build delivery || containers || complete

package host

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	graphs "github.com/Yui100901/matrestra/internal/modules/engine/app"
	graphscope "github.com/Yui100901/matrestra/internal/modules/engine/contract"
	projectscope "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	remote "github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type templateProject struct {
	id       string
	lock     api.RepoLock
	service  api.DeployTarget
	build    api.BuildProfile
	file     api.ArtifactRef
	set      api.VariableSet
	variable api.Setting
}

type transferTemplateLab struct {
	*transferLab
	graph    *graphs.Service
	from, to templateProject
	query    api.GraphTemplateQuery
}

func newTransferTemplateLab(t *testing.T) *transferTemplateLab {
	t.Helper()
	h := newTransfers(t, "test", "delivery.configure", "delivery.build", "engine.read", "engine.create", "engine.edit", "engine.publish", "engine.run",
		"projects.manage", "projects.automate", "projects.settings", "projects.settings_edit", "catalog.read", "nodes.read", "ssh.use", "ssh.read", "vault.use")
	g := graphService(t, h.roleLab)
	g.CheckProject = h.service.CheckGraphProject
	g.ResolveSetting = h.service.ResolveSetting
	h.svc.Graph = g
	h.svc.ResolveSetting = h.service.ResolveSetting
	h.svc.Variables = h.service.DeliveryVariables
	if err := g.Install(graphs.Provider{Spec: domain.Shell(), Handler: buildStep{h.svc}}, graphs.Provider{Spec: domain.Deploy(), Handler: deployStep{h.svc}}); err != nil {
		t.Fatal(err)
	}
	other := h.svc.Hosts[0]
	other.Fingerprint = "SHA256:" + strings.Repeat("B", 43)
	h.svc.Hosts = append(h.svc.Hosts, other)
	freeze := h.svc.Freeze
	h.svc.Freeze = func(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (remote.Target, error) {
		v, err := freeze(ctx, tx, a, id)
		if id == "beta" {
			v.Binding.Trusted.Fingerprint = other.Fingerprint
		}
		return v, err
	}
	for _, v := range h.svc.Hosts {
		h.svc.Builders = append(h.svc.Builders, domain.Builder{Space: h.space, User: "ci", Fingerprint: v.Fingerprint})
	}
	p := &transferTemplateLab{transferLab: h, graph: g}
	p.from.id = h.set.ProjectID
	targetProject := h.changeProject(t, api.ProjectChange{Action: "create", Name: "前台应用"})
	p.to.id = targetProject.ID
	h.changeProject(t, api.ProjectChange{Action: "environment", Name: "预演", ProjectID: p.to.id, Revision: targetProject.Revision})
	detail, err := h.service.Detail(h.ctx, api.ProjectRef{ID: p.to.id})
	if err != nil || len(detail.Environments) != 1 {
		t.Fatal("test environment", err)
	}
	p.from.service = h.target
	p.from.file = h.file
	c := h.target.DeployConfig
	c.ID, c.Revision, c.ProjectID, c.Name, c.Service = "", 0, p.to.id, "门户实例", "portal"
	c.Machine.ProjectID, c.Machine.Reference, c.Machine.Target = p.to.id, "beta-ref", "beta"
	c.Machine.Environment = detail.Environments[0].ID
	p.to.service, err = h.svc.ApplyTarget(h.actor, api.TargetApply{Config: c})
	if err != nil {
		t.Fatal("target", err)
	}
	for i, site := range []*templateProject{&p.from, &p.to} {
		word := "origin"
		caption := "源站"
		if i == 1 {
			word, caption = "portal", "门户"
			h.set = h.configure(t, api.RepoSet{ProjectID: site.id, Items: h.set.Items})
			site.file = h.seedArtifact(t, h.space, 0)
		}
		site.lock, err = h.svc.Lock(h.actor, api.RepoRef{ProjectID: site.id, Revision: h.set.Revision})
		if err != nil {
			t.Fatal("fixture lock", i, err)
		}
		profile := api.BuildProfile{ProjectID: site.id, Name: caption + "构建", Machine: site.service.Machine, Timeout: 45,
			Script: "echo " + word, Products: []api.BuildProduct{{Name: word, Path: "dist/" + word, Kind: "file"}, {Name: "static", Path: "public", Kind: "directory"}}}
		site.build, err = h.svc.ApplyBuild(h.actor, api.BuildApply{Profile: profile})
		if err != nil {
			t.Fatal("build", i, err)
		}
		set, err := h.service.ChangeVariableSet(h.actor, api.VariableSetChange{Action: "create", ProjectID: site.id, Name: caption + "变量"})
		if err != nil {
			t.Fatal("set", i, err)
		}
		scope := api.SettingScope{ProjectID: site.id, SetID: set.ID}
		site.variable = publishSetting(t, h.projectLab, h.actor, api.SettingChange{SettingScope: scope, Name: "APP_CHANNEL", Kind: "text", Value: "private-" + word, Change: "initial"})
		result, err := h.service.Settings(h.actor, scope)
		if err != nil || result.Set == nil {
			t.Fatal("missing set", i, err)
		}
		site.set = *result.Set
	}
	target := p.from.service.ID + "@1"
	src := api.GraphDraft{
		Nodes: []api.GraphNode{
			{ID: "legacy", Label: "private-caption", Type: "engine.start", Version: 1, Sources: []string{"MANUAL", "CRON", "WEBHOOK"},
				Parameters: []api.GraphPort{
					{Name: "oldrepo", Kind: "repository", Label: "private-default", Required: true, Default: &p.from.lock.ID},
					{Name: "APP_CHANNEL", Kind: "text", Required: true, Setting: &p.from.variable.SettingRef},
				}},
			buildNode(p.from.build, "buildOld", api.GraphInput{Name: "repository", From: "legacy", Port: "oldrepo"}),
			{ID: "shipOld", Type: "delivery.deploy", Version: 1, Inputs: []api.GraphInput{
				{Name: "target", Value: &target}, {Name: "artifact", From: "buildOld", Port: api.ProductPort("origin")},
			}},
			{ID: "doneOld", Type: "engine.end", Version: 1, Inputs: []api.GraphInput{{Name: "resultOld", From: "shipOld", Port: "deployment"}},
				Outputs: []api.GraphPort{{Name: "resultOld", Kind: "text", Required: true}}},
		},
		Edges: []api.GraphEdge{{From: "legacy", To: "buildOld"}, {From: "buildOld", To: "shipOld"}, {From: "shipOld", To: "doneOld"}},
	}
	// A second, dormant preset is an independent entry with a BLOB default.
	history := deploymentChain(p.from.service)
	history.Nodes[0].Sources = []string{}
	history.Nodes[0].Parameters[0].Default = &p.from.file.ID
	src.Nodes = append(src.Nodes, history.Nodes...)
	src.Edges = append(src.Edges, history.Edges...)
	wait := "1"
	dst := graphSequence(api.GraphNode{ID: "copy_1_1", Type: "engine.wait", Version: 1, Inputs: []api.GraphInput{{Name: "seconds", Value: &wait}}})
	save := func(project, name string, d api.GraphDraft) api.GraphTemplatePoint {
		v, err := g.Save(h.actor, api.SaveGraph{ProjectID: project, Name: name, Draft: d})
		if err != nil {
			t.Fatal("save", name, err)
		}
		return api.GraphTemplatePoint{ID: v.ID, ProjectID: project, Revision: v.Revision}
	}
	p.query = api.GraphTemplateQuery{Source: save(p.from.id, "站点发布预设", src), Target: save(p.to.id, "门户发布", dst)}
	return p
}

func (p *transferTemplateLab) plan(t *testing.T, index int) api.GraphTemplatePlan {
	t.Helper()
	list, err := p.graph.TemplateEntries(p.actor, p.query)
	if err != nil || len(list) != 2 || len(list[index-1].Issues) > 0 {
		t.Fatal("entries", err, list)
	}
	entry := list[index-1]
	values := map[string]string{"profile": p.to.build.ID + "@1", "repository": p.to.lock.ID, "artifact": p.to.file.ID,
		"product": api.ProductPort("portal"), "target": p.to.service.ID + "@1", "variables": fmt.Sprintf("%s@%d", p.to.set.ID, p.to.set.Revision)}
	in := api.GraphTemplatePlan{Query: p.query, Entry: index}
	for _, f := range entry.Fields {
		if values[f.Kind] == "" {
			t.Fatal("unexpected field", f)
		}
		if f.Kind == "variables" && (len(f.Options) != 1 || f.Options[0].Value != values[f.Kind] || !strings.Contains(f.Options[0].Label, p.to.set.Name)) {
			t.Fatal("wrong destination variable choices", f.Options)
		}
		in.Bindings = append(in.Bindings, api.GraphTemplateBinding{Key: f.Key, Value: values[f.Kind]})
	}
	if index == 1 && len(in.Bindings) != 5 || index == 2 && len(in.Bindings) != 2 {
		t.Fatal(entry)
	}
	p.secretFree(t, list)
	return in
}

func (p *transferTemplateLab) secretFree(t *testing.T, data any) {
	t.Helper()
	raw, _ := json.Marshal(data)
	for _, s := range []string{p.from.id, p.from.lock.ID, p.from.service.ID, p.from.build.ID, p.from.file.ID, p.from.set.ID,
		p.from.variable.ID, p.from.variable.Value, p.to.variable.Value, p.from.build.Script, p.to.build.Script, "legacy", "shipOld", "oldrepo",
		"resultOld", "buildOld", "private-caption", "private-default", "WEBHOOK", "CRON", "product_origin_id"} {
		if strings.Contains(string(raw), s) {
			t.Fatal("unexpected source field in projection")
		}
	}
}

func (p *transferTemplateLab) verified(t *testing.T, index int) (api.GraphTemplateApply, api.GraphDraft) {
	t.Helper()
	plan := p.plan(t, index)
	out, err := p.graph.TemplatePreview(p.actor, plan)
	if err != nil || out.Fragment == nil || len(out.Digest) != 64 || len(out.Issues) > 0 {
		t.Fatal("preview", err, out.Issues)
	}
	p.secretFree(t, out)
	if len(out.Fragment.Nodes[0].Sources) != 0 || out.Fragment.Nodes[0].ID == "copy_1_1" {
		t.Fatal("entry active or collision")
	}
	return api.GraphTemplateApply{Plan: plan, Digest: out.Digest}, *out.Fragment
}

func TestCrossProjectTemplate(t *testing.T) {
	p := newTransferTemplateLab(t)
	unrelated, err := p.service.ChangeVariableSet(p.actor, api.VariableSetChange{Action: "create", ProjectID: p.to.id, Name: "未匹配集合"})
	if err != nil {
		t.Fatal(err)
	}
	publishSetting(t, p.projectLab, p.actor, api.SettingChange{SettingScope: api.SettingScope{ProjectID: p.to.id, SetID: unrelated.ID},
		Name: "APP_ZONE", Kind: "text", Value: "unrelated", Change: "initial"})
	before, err := p.graph.Detail(p.actor, api.GraphRef{ID: p.query.Target.ID})
	if err != nil {
		t.Fatal(err)
	}
	source, err := p.graph.Detail(p.actor, api.GraphRef{ID: p.query.Source.ID})
	if err != nil {
		t.Fatal(err)
	}
	in, added := p.verified(t, 1)
	first := added.Nodes[0]
	if len(first.Parameters) != 2 || first.Parameters[0].Default == nil || *first.Parameters[0].Default != p.to.lock.ID ||
		first.Parameters[1].Setting == nil || *first.Parameters[1].Setting != p.to.variable.SettingRef {
		t.Fatal("missing target repository or variable")
	}
	raw, _ := json.Marshal(added)
	for _, marker := range []string{p.to.build.ID + "@1", p.to.service.ID + "@1", api.ProductPort("portal")} {
		if !strings.Contains(string(raw), marker) {
			t.Fatal("lost role")
		}
	}
	for i, b := range in.Plan.Bindings {
		altered := in
		altered.Plan.Bindings = slices.Clone(in.Plan.Bindings)
		switch b.Value {
		case p.to.lock.ID:
			altered.Plan.Bindings[i].Value = p.from.lock.ID
		case p.to.build.ID + "@1":
			altered.Plan.Bindings[i].Value = p.from.build.ID + "@1"
		case p.to.service.ID + "@1":
			altered.Plan.Bindings[i].Value = p.from.service.ID + "@1"
		case api.ProductPort("portal"):
			altered.Plan.Bindings[i].Value = api.ProductPort("static")
		default:
			altered.Plan.Bindings[i].Value = fmt.Sprintf("%s@%d", p.from.set.ID, p.from.set.Revision)
		}
		if v, err := p.graph.TemplatePreview(p.actor, altered.Plan); err == nil && (v.Fragment != nil || len(v.Issues) == 0) {
			t.Fatal("wrong project or product accepted", i)
		}
		if _, err := p.graph.TemplateAppend(p.actor, altered); err == nil {
			t.Fatal("replacement changed after preview")
		}
	}
	bad := in
	bad.Digest = strings.Repeat("0", 64)
	if _, err = p.graph.TemplateAppend(p.actor, bad); err == nil {
		t.Fatal("wrong digest")
	}
	saved, err := p.graph.TemplateAppend(p.actor, in)
	if err != nil || saved.Revision != 2 || saved.ProjectID != p.to.id || saved.Latest != 0 {
		t.Fatal(saved, err)
	}
	if _, err = p.graph.TemplateAppend(p.actor, in); !errors.Is(err, access.ErrConflict) {
		t.Fatal("duplicate append", err)
	}
	dst, err := p.graph.Detail(p.actor, api.GraphRef{ID: p.query.Target.ID})
	if err != nil || !reflect.DeepEqual(dst.Draft.Nodes, slices.Concat(before.Draft.Nodes, added.Nodes)) ||
		!slices.Equal(dst.Draft.Edges, slices.Concat(before.Draft.Edges, added.Edges)) || len(dst.Versions) > 0 {
		t.Fatal("changed pre-existing draft or published unexpectedly", err)
	}
	p.secretFree(t, dst.Draft)
	if v, err := p.graph.Detail(p.actor, api.GraphRef{ID: p.query.Source.ID}); err != nil || !reflect.DeepEqual(source, v) {
		t.Fatal("changed source", err)
	}
	p.query.Target.Revision = saved.Revision
	again, second := p.verified(t, 2)
	if len(second.Nodes) != 3 || *second.Nodes[0].Parameters[0].Default != p.to.file.ID {
		t.Fatal("unrelated entry or historical artifact")
	}
	if _, err = p.graph.TemplateAppend(p.actor, again); err != nil {
		t.Fatal(err)
	}
	dst, err = p.graph.Detail(p.actor, api.GraphRef{ID: p.query.Target.ID})
	if err != nil {
		t.Fatal(err)
	}
	review, err := p.graph.Preview(p.actor, api.SaveGraph{ID: dst.ID, Revision: dst.Revision, Name: dst.Name, Draft: dst.Draft})
	if err != nil || review.Plan == nil {
		t.Fatal("unpublishable result", err, review.Issues)
	}
	if p.sends != 0 || p.switches != 0 {
		t.Fatal("deployment during template edit")
	}
	p.runManualTemplate(t, second.Nodes[0].ID)
}

// The deployment fixture connects only to the in-memory relay. It must see no
// operation until the operator has explicitly enabled and published the entry.
func (p *transferTemplateLab) runManualTemplate(t *testing.T, entry string) {
	t.Helper()
	p.graph.Register(p.worker)
	p.worker.OnError = func(err error) { t.Error(err) }
	var run api.GraphRun
	for _, enabled := range []bool{false, true} {
		dst, err := p.graph.Detail(p.actor, api.GraphRef{ID: p.query.Target.ID})
		if err != nil {
			t.Fatal(err)
		}
		in := api.SaveGraph{ID: dst.ID, Revision: dst.Revision, Name: dst.Name, Draft: dst.Draft}
		if enabled {
			for i, node := range in.Draft.Nodes {
				if node.ID == entry {
					in.Draft.Nodes[i].Sources = []string{"MANUAL"}
				}
			}
			saved, err := p.graph.Save(p.actor, in)
			if err != nil {
				t.Fatal(err)
			}
			in.Revision = saved.Revision
		}
		preview, err := p.graph.Preview(p.actor, in)
		if err != nil || preview.Plan == nil {
			t.Fatal("manual preview", err, preview.Issues)
		}
		v, err := p.graph.Publish(p.actor, api.PublishGraph{ID: in.ID, Revision: in.Revision, Digest: preview.Plan.Digest})
		if err != nil {
			t.Fatal("publish", err)
		}
		run, err = p.graph.Start(p.actor, api.StartGraph{GraphRef: api.GraphRef{ID: in.ID, Version: v.Version}, Entry: entry, Key: rand.Text()})
		if !enabled && (err == nil || run.ID != "") || enabled && err != nil {
			t.Fatal("manual trigger", enabled, err)
		}
	}
	for range 8 {
		p.worker.Cycle(t.Context())
		progress, err := p.graph.Progress(p.actor, api.RunRef{ID: run.ID})
		if err != nil {
			t.Fatal(err)
		}
		if progress.Run.Status == "running" {
			continue
		}
		if progress.Run.Status != "success" {
			t.Fatal("manual deployment", progress.Run.Status, progress.Steps)
		}
		break
	}
	deployments, err := p.svc.Deployments(p.actor, api.DeploymentQuery{ProjectID: p.to.id})
	if err != nil || len(deployments.Items) != 1 || p.sends != 1 || p.switches != 1 {
		t.Fatal("expected one simulated deployment", err, p.sends, p.switches)
	}
	v := deployments.Items[0]
	if v.RunID != run.ID || v.Artifact.ID != p.to.file.ID || v.Target.ID != p.to.service.ID || v.Status != "success" {
		t.Fatal("deployment used unexpected bindings")
	}
}

func TestCrossProjectTemplateAuthorization(t *testing.T) {
	p := newTransferTemplateLab(t)
	in, _ := p.verified(t, 1)
	same := p.query
	same.Source.ProjectID = p.query.Target.ProjectID
	if _, err := p.graph.TemplateEntries(p.actor, same); err == nil {
		t.Fatal("forged project")
	}
	member, viewer := p.account(t, "template-reader")
	p.bind(t, member, p.create(t, "查看来源图", "engine.read"), graphscope.Scope(p.query.Source.ID))
	p.bind(t, member, p.create(t, "查看目标图", "engine.read"), graphscope.Scope(p.query.Target.ID))
	p.bind(t, member, p.create(t, "项目读取", "projects.read"), projectscope.Scope(p.query.Target.ProjectID))
	if _, err := p.graph.TemplateEntries(viewer, p.query); err == nil {
		t.Fatal("read hidden project")
	}
	p.bind(t, member, p.create(t, "来源项目读取", "projects.read"), projectscope.Scope(p.query.Source.ProjectID))
	if _, err := p.graph.TemplateEntries(viewer, p.query); err == nil {
		t.Fatal("missing target edit")
	}
	p.bind(t, member, p.create(t, "目标编辑", "engine.read", "engine.edit"), graphscope.Scope(p.query.Target.ID))
	if items, err := p.graph.TemplateEntries(viewer, p.query); err != nil || len(items) != 2 || len(items[0].Fields) != 0 || len(items[0].Issues) == 0 {
		t.Fatal("resource grants", items, err)
	}
	if _, err := p.graph.TemplateAppend(viewer, in); err == nil {
		t.Fatal("stolen preview")
	}
	use := p.svc.Use
	for _, denied := range []string{p.from.id, p.to.id} {
		p.svc.Use = func(ctx context.Context, tx *sql.Tx, a access.Subject, v api.ProjectUse) error {
			if v.ProjectID == denied {
				return access.ErrDenied
			}
			return use(ctx, tx, a, v)
		}
		if _, err := p.graph.TemplateAppend(p.actor, in); err == nil {
			t.Fatal("server use revoked")
		}
		p.svc.Use = use
	}
	if err := p.s.Withdraw(p.admin, withdraw(p.role)); err != nil {
		t.Fatal(err)
	}
	if _, err := p.graph.TemplateAppend(p.actor, in); err == nil {
		t.Fatal("role revoked after preview")
	}
	v, err := p.graph.Detail(viewer, api.GraphRef{ID: p.query.Target.ID})
	if err != nil || v.Revision != 1 {
		t.Fatal("changed unauthorized draft", err)
	}
}

func TestCrossProjectTemplateConflicts(t *testing.T) {
	for _, event := range []string{"edit source", "edit target", "publish", "archive source variables", "update target variables", "deploy revision"} {
		t.Run(event, func(t *testing.T) {
			p := newTransferTemplateLab(t)
			in, _ := p.verified(t, 1)
			where := p.query.Target
			if event == "edit source" {
				where = p.query.Source
			}
			v, err := p.graph.Detail(p.actor, api.GraphRef{ID: where.ID})
			if err != nil {
				t.Fatal(err)
			}
			save := api.SaveGraph{ID: v.ID, Revision: v.Revision, Name: v.Name, Draft: v.Draft}
			switch event {
			case "edit source", "edit target":
				save.Name += "变更"
				if _, err = p.graph.Save(p.actor, save); err != nil {
					t.Fatal(err)
				}
			case "publish":
				preview, err := p.graph.Preview(p.actor, save)
				if err != nil || preview.Plan == nil {
					t.Fatal("publish", err)
				}
				if _, err = p.graph.Publish(p.actor, api.PublishGraph{ID: v.ID, Revision: v.Revision, Digest: preview.Plan.Digest}); err != nil {
					t.Fatal(err)
				}
			case "archive source variables":
				c := api.VariableSetChange{Action: "archive", ProjectID: p.from.id, ID: p.from.set.ID, Revision: p.from.set.Revision}
				if _, err = p.service.ChangeVariableSet(p.actor, c); err != nil {
					t.Fatal(err)
				}
			case "update target variables":
				v := p.to.variable
				publishSetting(t, p.projectLab, p.actor, api.SettingChange{SettingScope: v.SettingScope, Name: v.Name, Kind: v.Kind, Base: v.SettingRef, Value: "other", Change: "next"})
			case "deploy revision":
				c := p.to.service.DeployConfig
				c.Name += "变更"
				ticket, err := p.svc.ReviewTarget(p.actor, api.TargetReview{Config: c})
				if err != nil {
					t.Fatal(err)
				}
				if _, err = p.svc.ApplyTarget(p.actor, api.TargetApply{Config: c, Token: ticket.Token}); err != nil {
					t.Fatal(err)
				}
			}
			before, err := p.graph.Detail(p.actor, api.GraphRef{ID: p.query.Target.ID})
			if err != nil {
				t.Fatal(err)
			}
			if _, err = p.graph.TemplateAppend(p.actor, in); err == nil {
				t.Fatal("stale preview applied")
			}
			after, err := p.graph.Detail(p.actor, api.GraphRef{ID: p.query.Target.ID})
			if err != nil || !reflect.DeepEqual(before, after) {
				t.Fatal("changed stale draft", err)
			}
		})
	}
}

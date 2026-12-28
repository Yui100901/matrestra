package host

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	relay "github.com/Yui100901/matrestra/internal/modules/delivery/runner"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	projectapp "github.com/Yui100901/matrestra/internal/modules/projects/app"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	remote "github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	sshexec "github.com/Yui100901/matrestra/internal/platform/remote"
)

// Use real inventory, group and project references. Only the SSH transport
// and the worker's filesystem are simulated by the delivery fixture.
func referenceMachine(t *testing.T, h *transferLab, env string) (api.ProjectUse, api.NodeGroup) {
	t.Helper()
	_, owner, _ := h.operator(t, "refmanager", "nodes.types", "nodes.create", "nodes.read", "nodes.groups", "nodes.manage")
	s := nodeService(h.roleLab)
	n, err := s.SaveServer(owner, api.SaveServer{SaveNode: api.SaveNode{Change: api.NodeChange{Action: "create", Name: "应用服务器", TypeID: "builtin.server", Version: 1, Endpoints: []api.NodeEndpoint{}}}})
	if err != nil {
		t.Fatal(err)
	}
	g := saveGroup(t, s, owner, api.NodeGroup{Servers: true, Name: "应用服务器组", Members: []api.NodePlacement{{ID: n.ID, Revision: n.Revision}}})
	h.service.ServerMembers = s.ServerMembers
	h.service.ServerReleases = h.svc.ServerReleases
	h.svc.Use = h.service.RequireUse
	h.svc.CheckEnvironment = projectapp.Environment
	detail, err := h.service.Detail(h.ctx, api.ProjectRef{ID: h.target.ProjectID})
	if err != nil {
		t.Fatal(err)
	}
	p := h.changeProject(t, api.ProjectChange{Action: "link", ProjectID: detail.Project.ID, Revision: detail.Project.Revision, Environment: env, EnvironmentRevision: 1, Target: n.ID, TargetRevision: n.Revision, Entry: "delivery", Fields: []string{"summary"}})
	detail, err = h.service.Detail(h.ctx, api.ProjectRef{ID: p.ID})
	if err != nil || len(detail.References) != 1 {
		t.Fatal("machine reference", detail, err)
	}
	l := detail.References[0]
	return api.ProjectUse{ProjectID: p.ID, Environment: env, Reference: l.ID, Purpose: "AUTOMATE", Target: l.Resource.ID, TargetRevision: l.Resource.Revision, Capability: l.Capability, Entry: l.Entry, Field: "summary"}, g
}

func TestServerProjectsAuthorizedEnvironmentAndAttempts(t *testing.T) {
	h := newTransfers(t, "test", "projects.automate", "catalog.read", "nodes.read", "nodes.groups")
	p := h.changeProject(t, api.ProjectChange{Action: "environment", ProjectID: h.target.ProjectID, Revision: 1, Name: "目标环境"})
	detail, err := h.service.Detail(h.actor, api.ProjectRef{ID: p.ID})
	if err != nil || len(detail.Environments) != 1 {
		t.Fatal(detail, err)
	}
	m, g := referenceMachine(t, h, detail.Environments[0].ID)
	link := h.workspace(t, "hidden project")
	link.Target, link.TargetRevision, link.Entry, link.Fields = m.Target, m.TargetRevision, "delivery", []string{"summary"}
	h.changeProject(t, link)
	h.target, err = h.svc.ApplyTarget(h.actor, api.TargetApply{Config: api.DeployConfig{ProjectID: p.ID, Machine: m, Service: "portal", Name: "入口实例"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = h.svc.ApplyProjectService(h.actor, api.ProjectServiceChange{ProjectService: api.ProjectService{ProjectID: p.ID, Service: "portal", Name: "入口服务"}}); err != nil {
		t.Fatal(err)
	}
	one := api.ServerProjectQuery{ServerID: m.Target, Revision: m.TargetRevision}
	team := api.ServerProjectQuery{GroupID: g.ID, Revision: g.Revision}
	member, reader, _ := h.operator(t, "referenceviewer", "nodes.read", "nodes.groups", "catalog.read")
	h.bind(t, member, h.create(t, "visible workspace", "projects.read", "delivery.read", "delivery.artifacts"), projects.Scope(p.ID))
	only := func(q api.ServerProjectQuery) api.ServerProject {
		t.Helper()
		v, err := h.service.ServerProjects(reader, q)
		if err != nil || v.More || len(v.Items) != 1 || v.Items[0].ProjectID != p.ID || v.Items[0].ServerID != m.Target || v.Items[0].EnvironmentID != m.Environment || v.Items[0].Environment != "目标环境" {
			t.Fatal(v, err)
		}
		raw, _ := json.Marshal(v)
		for _, bad := range []string{"hidden project", "SHA256:", "credential-", "/srv/", "host.example"} {
			if strings.Contains(string(raw), bad) {
				t.Fatal("private metadata", bad)
			}
		}
		return v.Items[0]
	}
	if len(only(one).Services) != 0 {
		t.Fatal("no project reference use grant")
	}
	grant := h.bind(t, member, h.create(t, "only this machine", "projects.automate"), projects.Reference(p.ID, m.Environment, m.Target, m.Reference))
	active := h.enqueue(t)
	h.worker.Cycle(t.Context())
	h.now = h.now.Add(time.Second)
	h.svc.Transfer = func(s sshexec.Session, r relay.Transfer) (relay.Receipt, error) {
		reply, err := h.remote(s, r)
		if r.Action == "stage" {
			reply.State = "aborted"
		}
		return reply, err
	}
	failed := h.enqueue(t)
	h.worker.Cycle(t.Context())
	item := only(team)
	if len(item.Services) != 1 {
		t.Fatal(item)
	}
	v := item.Services[0]
	if v.Service != "portal" || v.Name != "入口服务" || v.TargetName != "入口实例" || v.Active == nil || v.Active.ID != active.ID || v.Latest == nil || v.Latest.ID != failed.ID || v.Latest.Status != "failed" || v.LastFailure != nil {
		t.Fatal(v)
	}
	h.now = h.now.Add(time.Second)
	h.svc.Transfer = h.remote
	next := h.enqueue(t)
	h.worker.Cycle(t.Context())
	h.svc.Freeze = func(context.Context, *sql.Tx, access.Subject, string) (remote.Target, error) {
		t.Fatal("reading server references resolved credentials")
		return remote.Target{}, access.ErrDenied
	}
	v = only(one).Services[0]
	if v.Active == nil || v.Active.ID != next.ID || v.Latest == nil || v.Latest.ID != next.ID || v.LastFailure == nil || v.LastFailure.ID != failed.ID {
		t.Fatal("older failure lost", v)
	}
	filter := team
	filter.Keyword = "目标环境"
	only(filter)
	filter.Keyword = "hidden project"
	if page, err := h.service.ServerProjects(reader, filter); err != nil || len(page.Items) > 0 || page.More {
		t.Fatal("hidden project leaked", page, err)
	}
	for _, bad := range []api.ServerProjectQuery{{}, {ServerID: m.Target, GroupID: g.ID, Revision: g.Revision}, {ServerID: m.Target, Revision: m.TargetRevision + 1}, {GroupID: g.ID, Revision: g.Revision + 1}} {
		if page, err := h.service.ServerProjects(reader, bad); err == nil || len(page.Items) > 0 {
			t.Fatal("accepted stale source", page, err)
		}
	}
	if err := h.s.Withdraw(h.admin, withdraw(grant)); err != nil {
		t.Fatal(err)
	}
	if len(only(team).Services) != 0 {
		t.Fatal("revoked target use grant")
	}
	_, plain, _ := h.operator(t, "projectreader", "nodes.read", "catalog.read", "projects.read")
	if page, err := h.service.ServerProjects(plain, one); err != nil || len(page.Items) != 2 || len(page.Items[0].Services)+len(page.Items[1].Services) != 0 {
		t.Fatal("project-only reader", page, err)
	}
	if page, err := h.service.ServerProjects(plain, team); !errors.Is(err, access.ErrDenied) || len(page.Items) > 0 {
		t.Fatal("no group grant", page, err)
	}
	h.service.ServerReleases = nil
	if len(only(one).Services) != 0 {
		t.Fatal("no delivery adapter")
	}
}

func TestServerProjectsEnvironmentAndPartialGroup(t *testing.T) {
	h := newTransfers(t, "test", "projects.automate", "catalog.read", "nodes.read", "nodes.groups")
	id := h.target.ProjectID
	h.changeProject(t, api.ProjectChange{Action: "environment", ProjectID: id, Revision: 1, Name: "A"})
	h.changeProject(t, api.ProjectChange{Action: "environment", ProjectID: id, Revision: 2, Name: "B"})
	detail, err := h.service.Detail(h.actor, api.ProjectRef{ID: id})
	if err != nil || len(detail.Environments) != 2 {
		t.Fatal("environment fixture", err)
	}
	envA, envB := detail.Environments[0], detail.Environments[1]
	m, g := referenceMachine(t, h, envA.ID)
	h.changeProject(t, api.ProjectChange{Action: "link", ProjectID: id, Revision: 4, Environment: envB.ID, EnvironmentRevision: envB.Revision, Target: m.Target, TargetRevision: m.TargetRevision, Entry: "delivery", Fields: []string{"summary"}})
	if _, err = h.svc.ApplyTarget(h.actor, api.TargetApply{Config: api.DeployConfig{ProjectID: id, Machine: m, Service: "app", Name: "环境专属实例"}}); err != nil {
		t.Fatal("target", err)
	}
	_, owner, _ := h.operator(t, "groupowner", "nodes.types", "nodes.create", "nodes.read", "nodes.groups", "nodes.manage")
	s := nodeService(h.roleLab)
	n, err := s.SaveServer(owner, api.SaveServer{SaveNode: api.SaveNode{Change: api.NodeChange{Action: "create", Name: "另一台主机", TypeID: "builtin.server", Version: 1, Endpoints: []api.NodeEndpoint{}}}})
	if err != nil {
		t.Fatal(err)
	}
	g.Members = append(g.Members, api.NodePlacement{ID: n.ID, Revision: n.Revision})
	g = saveGroup(t, s, owner, g)
	member, reader, _ := h.operator(t, "partialreader", "nodes.approve", "catalog.read", "projects.read", "delivery.read", "delivery.artifacts")
	role := h.create(t, "one server only", "nodes.read")
	h.bind(t, member, role, nodes.Scope(api.Node{Kind: "server", ID: m.Target}))
	h.bind(t, member, h.create(t, "environment only", "projects.automate"), projects.Reference(id, m.Environment, m.Target, m.Reference))
	team := api.ServerProjectQuery{GroupID: g.ID, Revision: g.Revision}
	if page, err := h.service.ServerProjects(reader, team); err == nil || len(page.Items) != 0 {
		t.Fatal("partial group leaked", err)
	}
	check := func(in api.ServerProjectQuery) {
		t.Helper()
		page, err := h.service.ServerProjects(reader, in)
		if err != nil || len(page.Items) != 2 {
			t.Fatal("visible references", page, err)
		}
		for _, row := range page.Items {
			if row.EnvironmentID == envA.ID {
				if len(row.Services) != 1 || row.Services[0].TargetName != "环境专属实例" {
					t.Fatal("missing authorized service", row)
				}
			} else if row.EnvironmentID != envB.ID || len(row.Services) != 0 {
				t.Fatal("cross-environment leak", row)
			}
		}
	}
	check(api.ServerProjectQuery{ServerID: m.Target, Revision: m.TargetRevision})
	h.bind(t, member, role, nodes.Scope(api.Node{Kind: "server", ID: n.ID}))
	check(team)
}

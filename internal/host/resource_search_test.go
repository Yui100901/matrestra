package host

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/catalog"
	index "github.com/Yui100901/matrestra/internal/modules/catalog/app"
	"github.com/Yui100901/matrestra/internal/modules/nodes"
	node "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	project "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/search"
)

func lookup(t *testing.T, r *search.Registry, ctx context.Context, q api.ResourceQuery, want int) api.ResourceResults {
	t.Helper()
	got, err := r.Search(ctx, q)
	if err != nil || got.Partial || got.Total != want || len(got.Items) > want {
		t.Fatalf("query %+v: want %d, got %+v, %v", q, want, got, err)
	}
	return got
}

func TestResourceSearchProjects(t *testing.T) {
	h := newProjectLab(t)
	r := &search.Registry{Runtime: h.runtime()}
	r.Register("projects", h.service.FindProjects, "project", "environment")
	a, b := h.workspace(t, "东区 Billing"), h.workspace(t, "东区 Billing")
	c := h.changeProject(t, api.ProjectChange{Action: "create", Name: "东区", Description: "受限说明"})
	h.changeProject(t, api.ProjectChange{Action: "create", Name: a.ProjectID})
	hit := lookup(t, r, h.ctx, api.ResourceQuery{Keyword: "东区", Limit: 1}, 5)
	if len(hit.Items) != 1 || hit.Items[0].ID != c.ID {
		t.Fatal(hit)
	}
	exact := lookup(t, r, h.ctx, api.ResourceQuery{Keyword: a.ProjectID}, 3)
	if exact.Items[0].ID != a.ProjectID || exact.Items[1].Name != a.ProjectID {
		t.Fatal(exact)
	}
	q := api.ResourceQuery{Keyword: "  测试  东区     BILLING ", Limit: 1}
	first := lookup(t, r, h.ctx, q, 2).Items[0]
	q.Offset = 1
	next := lookup(t, r, h.ctx, q, 2).Items[0]
	if first.ParentID >= next.ParentID || first.Kind != "environment" || next.Parent != "东区 Billing" || next.ID == first.ID {
		t.Fatal(first, next)
	}
	q.Offset = 2
	if len(lookup(t, r, h.ctx, q, 2).Items) != 0 {
		t.Fatal("end of results")
	}
	lookup(t, r, h.ctx, api.ResourceQuery{Keyword: "受限说明"}, 0)
	m, other := h.account(t, "reader")
	binding := h.bind(t, m, h.create(t, "单项目", "projects.read"), project.Scope(a.ProjectID))
	p := lookup(t, r, other, api.ResourceQuery{Keyword: "东区", Kind: "project"}, 1)
	if p.Items[0].ID != a.ProjectID {
		t.Fatal(p)
	}
	lookup(t, r, other, api.ResourceQuery{Keyword: b.ProjectID}, 0)
	lookup(t, r, other, api.ResourceQuery{Keyword: "东区 测试"}, 1)
	if err := h.s.Withdraw(h.admin, withdraw(binding)); err != nil {
		t.Fatal(err)
	}
	lookup(t, r, other, api.ResourceQuery{Keyword: "东区"}, 0)
	h.changeProject(t, api.ProjectChange{Action: "delete", ProjectID: b.ProjectID, Revision: b.Revision})
	lookup(t, r, h.ctx, api.ResourceQuery{Keyword: b.ProjectID}, 0)
	for _, bad := range []api.ResourceQuery{{Keyword: "  "}, {Keyword: "x", Offset: -1}, {Keyword: "x", Limit: 101}, {Keyword: "x", Offset: math.MaxInt}, {Keyword: strings.Repeat("中", 129)}} {
		if _, err := r.Search(h.ctx, bad); !errors.Is(err, access.ErrInvalid) {
			t.Fatal(bad, err)
		}
	}
}

func TestResourceSearchDirectory(t *testing.T) {
	h := featureFixture(t, catalog.Bundle)
	_, editor, _ := h.operator(t, "tagger", "catalog.read", "catalog.edit", "catalog.define")
	me, err := h.s.Me(editor)
	if err != nil {
		t.Fatal(err)
	}
	s := index.Service{Runtime: h.runtime()}
	r := &search.Registry{Runtime: h.runtime()}
	r.Register("catalog", s.FindResources, "resource")
	if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		for _, row := range []struct{ space, id, name string }{{me.Space.ID, "local", "地面 1"}, {me.Space.ID, "dead", "地面过期"}, {"other", "foreign", "地面 2"}} {
			v := resource(row.id, row.name)
			if err := index.Index(ctx, tx, row.space, v); err != nil {
				return err
			}
			if row.id == "dead" {
				v.Revision++
				v.Retired = true
				if err := index.Index(ctx, tx, row.space, v); err != nil {
					return err
				}
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var d api.CatalogSchema
	for _, f := range []api.CatalogField{{Name: "楼面巡检", Type: "tag"}, {Name: "内部文本", Type: "text"}} {
		d, err = s.Define(editor, api.CatalogDefine{Revision: d.Revision, Field: f})
		if err != nil {
			t.Fatal(err)
		}
	}
	change := api.CatalogEdit{SchemaRevision: d.Revision, Targets: []api.CatalogTarget{{ID: "local", Revision: 1}}, Patch: []api.CatalogValue{{Field: d.Fields[0].ID, Value: "true"}, {Field: d.Fields[1].ID, Value: "私有字段内容"}}}
	if _, err := s.Apply(editor, api.CatalogApply{Change: change}); err != nil {
		t.Fatal(err)
	}
	p := lookup(t, r, editor, api.ResourceQuery{Keyword: "巡检  地面"}, 1)
	if !p.Items[0].Catalog || p.Items[0].ID != "local" {
		t.Fatal(p)
	}
	lookup(t, r, editor, api.ResourceQuery{Keyword: "地面"}, 1)
	for _, id := range []string{"local", "foreign", "dead", "loc"} {
		page, err := s.Search(editor, api.CatalogQuery{ID: id, Limit: 1})
		if err != nil || (id == "local") != (page.Total == 1) {
			t.Fatal("exact lookup", id, page, err)
		}
	}
	if _, err := s.SaveView(editor, api.CatalogView{Name: "not a filter", Query: api.CatalogQuery{ID: "local"}}); !errors.Is(err, access.ErrInvalid) {
		t.Fatal(err)
	}
	for _, v := range []string{"内部文本", "私有字段", "foreign"} {
		lookup(t, r, editor, api.ResourceQuery{Keyword: v}, 0)
	}
	raw, _ := json.Marshal(p)
	if strings.Contains(string(raw), "巡检") || strings.Contains(string(raw), "字段") {
		t.Fatal("projection exposed field data")
	}
}

func TestResourceSearchNativeAndGroup(t *testing.T) {
	h := featureFixture(t, catalog.Bundle, nodes.Bundle)
	_, owner, _ := h.operator(t, "manages", "nodes.types", "nodes.define", "nodes.create", "nodes.read", "nodes.manage", "nodes.groups", "catalog.read")
	n := nodeService(h)
	typ := nodeType(t, n, owner, "独立仪表")
	a, b := addNode(t, n, owner, typ, "园区主机"), addNode(t, n, owner, typ, "园区主机")
	g := saveGroup(t, n, owner, api.NodeGroup{Name: "园区分组", Members: []api.NodePlacement{{ID: a.ID, Revision: 1}, {ID: b.ID, Revision: 1}}})
	s := index.Service{Runtime: h.runtime()}
	r := &search.Registry{Runtime: h.runtime()}
	r.Register("catalog", s.FindResources, "node", "server", "resource")
	r.Register("nodes", n.FindNodes, "node", "server")
	r.Register("nodes", n.FindGroups, "group")
	def := sampleType("主机类型")
	def.Kind = "server"
	serverType, err := n.Publish(owner, api.PublishNodeType{Definition: def})
	if err != nil {
		t.Fatal(err)
	}
	server := addNode(t, n, owner, serverType, "机房 001")
	match := lookup(t, r, owner, api.ResourceQuery{Keyword: "服务器 001", Kind: "server"}, 1).Items[0]
	if match.ID != server.ID || match.Catalog {
		t.Fatal(match)
	}
	p := lookup(t, r, owner, api.ResourceQuery{Keyword: "园区"}, 3)
	for _, v := range p.Items {
		if v.Catalog {
			t.Fatal("native destination lost", v)
		}
	}
	lookup(t, r, owner, api.ResourceQuery{Keyword: "node.test"}, 0)
	lookup(t, r, owner, api.ResourceQuery{Keyword: g.ID, Kind: "group"}, 1)
	m, reader, _ := h.operator(t, "groupreader", "nodes.groups")
	h.bind(t, m, h.create(t, "单节点", "nodes.read"), node.Scope(a))
	p = lookup(t, r, reader, api.ResourceQuery{Keyword: "园区"}, 1)
	if p.Items[0].ID != a.ID {
		t.Fatal(p)
	}
	lookup(t, r, reader, api.ResourceQuery{Keyword: b.ID}, 0)
	_, directory, _ := h.operator(t, "directory", "catalog.read")
	p = lookup(t, r, directory, api.ResourceQuery{Keyword: "园区"}, 2)
	for _, v := range p.Items {
		if !v.Catalog {
			t.Fatal("directory target escaped", v)
		}
	}
	h.activate(t, "nodes", false)
	lookup(t, r, directory, api.ResourceQuery{Keyword: "园区"}, 0)
}

func TestResourceSearchDevice(t *testing.T) {
	h := deviceFixture(t)
	d := h.issue(t, false).invite
	r := &search.Registry{Runtime: h.runtime()}
	r.Register("identity", h.device.FindDevices, "device")
	_, reader, _ := h.operator(t, "identities", "identity.read")
	for _, term := range []string{d.Device.ID, h.node.Name, h.node.ID} {
		got := lookup(t, r, reader, api.ResourceQuery{Keyword: term}, 1).Items[0]
		if got.ID != d.Device.ID || got.ParentID != h.node.ID || got.Name != h.node.Name {
			t.Fatal(got)
		}
	}
	lookup(t, r, reader, api.ResourceQuery{Keyword: d.Code}, 0)
	_, onlyNodes, _ := h.operator(t, "onlynodes", "nodes.read")
	lookup(t, r, onlyNodes, api.ResourceQuery{Keyword: h.node.Name}, 0)
}

func TestResourceSearchPartialAndLargePage(t *testing.T) {
	h := newProjectLab(t)
	r := &search.Registry{Runtime: h.runtime()}
	me, err := h.s.Me(h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	const count = 10000
	if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `WITH RECURSIVE nums(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM nums WHERE n<?)
   INSERT INTO project_workspaces(space_id,id,name,revision) SELECT ?,printf('id-%05d',n),printf('配电柜-%05d',n),1 FROM nums`, count, me.Space.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	calls := 0
	r.Register("projects", func(ctx context.Context, tx *sql.Tx, a access.Subject, into *search.Collector) error {
		calls++
		return h.service.FindProjects(ctx, tx, a, into)
	}, "project", "environment")
	q := api.ResourceQuery{Keyword: "配电柜"}
	start := time.Now()
	page := lookup(t, r, h.ctx, q, count)
	took := time.Since(start)
	raw, err := json.Marshal(page)
	if err != nil || len(raw) > 4096 || calls != 1 || len(page.Items) != 20 || page.Items[0].ID != "id-00001" {
		t.Fatal(err, calls, page)
	}
	t.Logf("%d projects, %d provider call with one data query, first page %v, %d JSON bytes", count, calls, took, len(raw))
	q.Offset = count - 3
	late := lookup(t, r, h.ctx, q, count)
	if len(late.Items) != 3 || late.Items[2].ID != fmt.Sprintf("id-%05d", count) {
		t.Fatal(late)
	}
	r.Register("catalog", func(ctx context.Context, _ *sql.Tx, _ access.Subject, into *search.Collector) error {
		into.Add(api.ResourceHit{Kind: "resource", ID: "discard", Name: q.Keyword})
		return context.DeadlineExceeded
	}, "resource")
	q.Offset = 0
	q.Kind = "project"
	lookup(t, r, h.ctx, q, count)
	q.Kind = ""
	partial, err := r.Search(h.ctx, q)
	if err != nil || !partial.Partial || partial.Total != count || partial.Items[0] != page.Items[0] {
		t.Fatal(partial, err)
	}
	stopped, cancel := context.WithCancel(h.ctx)
	cancel()
	if p, err := r.Search(stopped, q); err == nil || p.Total != 0 {
		t.Fatal("ignored cancellation")
	}
}

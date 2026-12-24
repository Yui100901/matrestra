package host

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/catalog"
	index "github.com/Yui100901/matrestra/internal/modules/catalog/app"
	"github.com/Yui100901/matrestra/internal/modules/projects"
	projectapp "github.com/Yui100901/matrestra/internal/modules/projects/app"
	"github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

type projectLab struct {
	*roleLab
	service *projectapp.Service
	ctx     context.Context
	binding api.Binding
	facts   contract.Facts
}

func newProjectLab(t *testing.T, extras ...module.Bundle) *projectLab {
	h := featureFixture(t, append([]module.Bundle{catalog.Bundle, projects.Bundle}, extras...)...)
	_, ctx, b := h.operator(t, "projectmanager", "projects.read", "projects.manage", "projects.create", "projects.link", "catalog.read")
	lab := &projectLab{roleLab: h, ctx: ctx, binding: b, facts: contract.Facts{Capability: 1, Fields: []string{"summary", "property.a", "action.reset"}, GroupsDigest: "alpha"}}
	lab.service = &projectapp.Service{Runtime: h.runtime(), Providers: projectapp.Providers{Link: index.Link, Unlink: index.Unlink, Summaries: index.Summaries, Facts: func(context.Context, *sql.Tx, string, api.Resource) (contract.Facts, error) { return lab.facts, nil }}}
	acct, err := h.s.Me(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		return index.Index(ctx, tx, acct.Space.ID, resource("target", "共用节点"))
	}); err != nil {
		t.Fatal(err)
	}
	return lab
}
func (h *projectLab) prepare(t *testing.T, c api.ProjectChange) (api.ProjectImpact, api.ApplyProject) {
	t.Helper()
	s := h.service
	impact, err := s.Preview(h.ctx, c)
	if err != nil {
		t.Fatal("preview", err)
	}
	in := api.ApplyProject{Change: c}
	if impact.RequiresProof {
		ticket, err := s.Review(h.ctx, api.ProjectReview{Change: c, Proof: operatorProof()})
		if err != nil {
			t.Fatal("review", err)
		}
		in.Token = ticket.Token
	}
	return impact, in
}
func (h *projectLab) changeProject(t *testing.T, c api.ProjectChange) api.Project {
	t.Helper()
	impact, in := h.prepare(t, c)
	p, err := h.service.Apply(h.ctx, in)
	if err != nil || p.Revision != impact.NextRevision {
		t.Fatal("apply", p, err)
	}
	return p
}
func (h *projectLab) workspace(t *testing.T, name string) api.ProjectChange {
	t.Helper()
	p := h.changeProject(t, api.ProjectChange{Action: "create", Name: name})
	c := api.ProjectChange{Action: "environment", Name: "测试", ProjectID: p.ID, Revision: 1}
	p = h.changeProject(t, c)
	if _, err := h.service.Apply(h.ctx, api.ApplyProject{Change: c}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("overwrite", err)
	}
	d, err := h.service.Detail(h.ctx, api.ProjectRef{ID: p.ID})
	if err != nil || len(d.Environments) != 1 {
		t.Fatal("env", d, err)
	}
	return api.ProjectChange{ProjectID: p.ID, Revision: p.Revision, Action: "link", Environment: d.Environments[0].ID, EnvironmentRevision: 1, Target: "target", TargetRevision: 1, Fields: []string{"property.a", "action.reset"}, Entry: "panel"}
}
func (h *projectLab) attachResource(t *testing.T, name string) api.ProjectUse {
	t.Helper()
	c := h.workspace(t, name)
	p := h.changeProject(t, c)
	d, err := h.service.Detail(h.ctx, api.ProjectRef{ID: p.ID})
	if err != nil || len(d.References) != 1 || len(d.References[0].Purposes) != 0 {
		t.Fatal("link grants access", d, err)
	}
	return api.ProjectUse{ProjectID: p.ID, Environment: c.Environment, Reference: d.References[0].ID, Purpose: "CONTROL", Target: c.Target, TargetRevision: 1, Capability: 1, Entry: c.Entry, Field: "action.reset"}
}
func TestProjectScopedReferences(t *testing.T) {
	h := newProjectLab(t)
	a, b := h.attachResource(t, "A"), h.attachResource(t, "B")
	s := h.service
	for _, p := range []string{"READ", "LOG", "SUBSCRIBE", "CONTROL", "AUTOMATE"} {
		in := a
		in.Purpose = p
		if err := s.CheckUse(h.ctx, in); !errors.Is(err, access.ErrDenied) {
			t.Fatal("link implies", p, err)
		}
	}
	m, viewer, _ := h.operator(t, "limited", "catalog.read")
	h.bind(t, m, h.create(t, "view B", "projects.read"), contract.Scope(b.ProjectID))
	h.bind(t, m, h.create(t, "control A", "projects.control"), contract.Reference(a.ProjectID, a.Environment, a.Target, a.Reference))
	h.bind(t, m, h.create(t, "read B", "projects.inspect"), contract.Reference(b.ProjectID, b.Environment, b.Target, b.Reference))
	page, err := s.Search(viewer, api.ProjectQuery{Limit: 1})
	if err != nil || page.Total != 1 || page.Items[0].ID != b.ProjectID {
		t.Fatal("pagination", page, err)
	}
	if err := s.CheckUse(viewer, a); err != nil {
		t.Fatal("control A", err)
	}
	if err := s.CheckUse(viewer, b); !errors.Is(err, access.ErrDenied) {
		t.Fatal("control B", err)
	}
	b.Purpose = "READ"
	b.Field = "property.a"
	if err := s.CheckUse(viewer, b); err != nil {
		t.Fatal("read B", err)
	}
	for _, mutate := range []func(*api.ProjectUse){
		func(v *api.ProjectUse) { v.Reference = b.Reference }, func(v *api.ProjectUse) { v.Entry = "other" },
		func(v *api.ProjectUse) { v.Field = "action.unknown" }, func(v *api.ProjectUse) { v.Capability = 2 }, func(v *api.ProjectUse) { v.Environment = b.Environment },
	} {
		v := a
		mutate(&v)
		if s.CheckUse(viewer, v) == nil {
			t.Fatal("scope bypass", v)
		}
	}
	c := api.ProjectChange{Action: "unlink", ProjectID: a.ProjectID, Revision: 3, Reference: a.Reference}
	impact, in := h.prepare(t, c)
	if impact.Grants == 0 || len(impact.References) != 1 {
		t.Fatal("impact", impact)
	}
	if _, err := s.Apply(h.ctx, in); err != nil {
		t.Fatal(err)
	}
	if err := s.CheckUse(viewer, a); !errors.Is(err, access.ErrDenied) {
		t.Fatal("link survived", err)
	}
	if err := s.CheckUse(viewer, b); err != nil {
		t.Fatal("B deleted", err)
	}
	acct, err := h.s.Me(viewer)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		busy, err := index.Referenced(ctx, tx, acct.Space.ID, "target")
		if err == nil && !busy {
			return errors.New("B no longer protects shared resource")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	h.changeProject(t, api.ProjectChange{Action: "delete", ProjectID: b.ProjectID, Revision: 3})
	if _, err := s.Detail(h.ctx, api.ProjectRef{ID: b.ProjectID}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("retired", err)
	}
	catalogService := index.Service{Runtime: h.runtime()}
	if got, err := catalogService.Search(viewer, api.CatalogQuery{}); err != nil || got.Total != 1 {
		t.Fatal("resource removed", got, err)
	}
}

func TestProjectRechecks(t *testing.T) {
	h := newProjectLab(t)
	c := h.workspace(t, "版本")
	_, in := h.prepare(t, c)
	h.facts.Capability++
	if _, err := h.service.Apply(h.ctx, in); !errors.Is(err, access.ErrConflict) {
		t.Fatal("capability", err)
	}
	_, in = h.prepare(t, c)
	h.facts.GroupsDigest = "beta"
	if _, err := h.service.Apply(h.ctx, in); !errors.Is(err, access.ErrConflict) {
		t.Fatal("groups", err)
	}
	_, in = h.prepare(t, c)
	if err := h.s.Withdraw(h.admin, withdraw(h.binding)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.service.Apply(h.ctx, in); !errors.Is(err, access.ErrDenied) {
		t.Fatal("revoked", err)
	}
}

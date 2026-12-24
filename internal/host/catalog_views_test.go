package host

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/catalog"
	index "github.com/Yui100901/matrestra/internal/modules/catalog/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestCatalogViewsRequeryAfterEditsRetirementAndRevocation(t *testing.T) {
	h := featureFixture(t, catalog.Bundle)
	_, editor, _ := h.operator(t, "editor", "catalog.read", "catalog.edit", "catalog.define")
	member, user := h.account(t, "reader")
	role := h.create(t, "只读导出", "catalog.read", "catalog.export")
	me, err := h.s.Me(user)
	if err != nil {
		t.Fatal(err)
	}
	s := index.Service{Runtime: h.runtime()}
	d, err := s.Define(editor, api.CatalogDefine{Field: api.CatalogField{Name: "楼层", Type: "number"}})
	if err != nil {
		t.Fatal(err)
	}
	d, err = s.Define(editor, api.CatalogDefine{Revision: d.Revision, Field: api.CatalogField{Name: "重点", Type: "tag"}})
	if err != nil {
		t.Fatal(err)
	}
	floor := api.CatalogValue{Field: d.Fields[0].ID, Value: "2"}
	tag := api.CatalogValue{Field: d.Fields[1].ID, Value: "true"}
	put := func(v api.Resource) {
		t.Helper()
		if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error { return index.Index(ctx, tx, me.Space.ID, v) }); err != nil {
			t.Fatal(err)
		}
	}
	create := func(v api.Resource, patch ...api.CatalogValue) {
		t.Helper()
		put(v)
		if _, err := s.Apply(editor, api.CatalogApply{Change: api.CatalogEdit{SchemaRevision: d.Revision, Targets: []api.CatalogTarget{{ID: v.ID, Revision: 1}}, Patch: patch}}); err != nil {
			t.Fatal(err)
		}
	}
	a, b, c := resource("a", "灯一"), resource("b", "灯二"), resource("c", "灯三")
	create(a, floor, tag)
	create(b, floor)
	create(resource("hidden", "灯四"), floor, tag)
	bindA := h.bind(t, member, role, a.Scope)
	bindB := h.bind(t, member, role, b.Scope)
	view := api.CatalogView{Name: "二楼重点灯", Query: api.CatalogQuery{Keyword: "灯", Kind: "device", Conditions: []api.CatalogValue{{Field: floor.Field, Value: "2.0"}, tag}}}
	v, err := s.SaveView(user, view)
	if err != nil || v.Revision != 1 || v.Query.Conditions[0].Value != "2" {
		t.Fatal(v, err)
	}
	if _, err = s.SaveView(user, view); !errors.Is(err, access.ErrConflict) {
		t.Fatal("duplicate view", err)
	}
	if others, err := s.Views(editor); err != nil || len(others) != 0 {
		t.Fatal("shared personal view", others, err)
	}
	if _, err = s.SaveView(editor, v); !errors.Is(err, access.ErrDenied) {
		t.Fatal("overwrote foreign view", err)
	}
	ref := api.CatalogViewRef{ID: v.ID, Revision: v.Revision}
	if err = s.RemoveView(editor, ref); !errors.Is(err, access.ErrDenied) {
		t.Fatal("deleted foreign view", err)
	}
	check := func(n int) {
		t.Helper()
		views, err := s.Views(user)
		if err != nil || len(views) != 1 {
			t.Fatal(views, err)
		}
		for _, call := range []func(context.Context, api.CatalogQuery) (api.CatalogPage, error){s.Search, s.Export, s.Suggest} {
			q := views[0].Query
			q.Limit = 1
			for offset := 0; offset <= n; offset++ {
				q.Offset = offset
				p, err := call(user, q)
				if err != nil || p.Total != n || len(p.Items) != min(n-offset, 1) {
					t.Fatal(n, offset, p, err)
				}
				if len(p.Items) > 0 && (p.Items[0].ID == "hidden" || p.Items[0].ID == "b") {
					t.Fatal("partial or unauthorized match", p)
				}
			}
		}
	}
	check(1)
	create(c, floor, tag)
	bindC := h.bind(t, member, role, c.Scope)
	check(2)
	a.Retired = true
	a.Revision++
	put(a)
	check(1)
	if err = h.s.Withdraw(h.admin, withdraw(bindC)); err != nil {
		t.Fatal(err)
	}
	check(0)
	v.Name = "夜班重点"
	newer, err := s.SaveView(user, v)
	if err != nil || newer.Revision != 2 {
		t.Fatal(newer, err)
	}
	if err = s.RemoveView(user, ref); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale delete", err)
	}
	if err = s.RemoveView(user, api.CatalogViewRef{ID: v.ID, Revision: 2}); err != nil {
		t.Fatal(err)
	}
	if list, err := s.Views(user); err != nil || len(list) != 0 {
		t.Fatal(list, err)
	}
	if _, err = s.Search(user, api.CatalogQuery{Conditions: []api.CatalogValue{floor, floor}}); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("repeated condition", err)
	}
	for _, b := range []api.Binding{bindA, bindB} {
		if err = h.s.Withdraw(h.admin, withdraw(b)); err != nil {
			t.Fatal(err)
		}
	}
	if p, err := s.Export(user, v.Query); !errors.Is(err, access.ErrDenied) || p.Total != 0 || len(p.Items) != 0 {
		t.Fatal("revoked export", p, err)
	}
	if _, err = s.Views(user); !errors.Is(err, access.ErrDenied) {
		t.Fatal("revoked list", err)
	}
}

package host

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"slices"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/catalog"
	index "github.com/Yui100901/matrestra/internal/modules/catalog/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestCatalogUpgradeFromIndexOnly(t *testing.T) {
	old := catalog.Bundle
	ddl, err := fs.ReadFile(old.Migrations, "migrations/001_index.sql")
	if err != nil {
		t.Fatal(err)
	}
	old.Migrations = fstest.MapFS{"migrations/001_index.sql": &fstest.MapFile{Data: ddl}}
	var manifest map[string]json.RawMessage
	if err = json.Unmarshal(old.Manifest, &manifest); err != nil {
		t.Fatal(err)
	}
	manifest["tables"] = json.RawMessage(`["catalog_entries","catalog_links"]`)
	old.Manifest, err = json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	h := newLab(t, old)
	v := resource("existing", "已有主机")
	if err = h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		// Seed the legacy column set, before updated_at exists.
		_, err := tx.ExecContext(ctx, `INSERT INTO catalog_entries
 (space_id,id,owner,kind,name,project,environment,node,object_id,revision,retired)
 VALUES(?,?,?,?,?,?,?,?,?,?,?)`, "east", v.ID, v.Owner, v.Kind, v.Name, v.Scope.Project, v.Scope.Environment, v.Scope.Node, v.Scope.Object, v.Revision, v.Retired)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	h.bundles[len(h.bundles)-1] = catalog.Bundle
	for range 2 {
		h.reopen()
		var name string
		var revision, profiles, updated int
		if err = h.db.Read().QueryRow("SELECT name,revision,updated_at,(SELECT count(*) FROM catalog_profiles) FROM catalog_entries WHERE id='existing'").Scan(&name, &revision, &updated, &profiles); err != nil || name != v.Name || revision != 1 || profiles != 0 || updated != 0 {
			t.Fatal("legacy catalog data changed", name, revision, profiles, err)
		}
	}
}

func TestCatalogFieldsSharedAcrossKindsAndIsolated(t *testing.T) {
	h := featureFixture(t, catalog.Bundle)
	_, editor, _ := h.operator(t, "editor", "catalog.read", "catalog.edit", "catalog.define", "catalog.export")
	m, reader := h.account(t, "viewer")
	me, err := h.s.Me(editor)
	if err != nil {
		t.Fatal(err)
	}
	s := index.Service{Runtime: h.runtime()}
	rows := []api.Resource{resource("lamp", "A灯"), resource("host", "B服务器"), resource("health", "C服务")}
	rows[1].Kind = "server"
	rows[2].Kind = "service"
	h.bind(t, m, h.create(t, "查看单台", "catalog.read"), rows[0].Scope)
	put := func(space string, v api.Resource) {
		t.Helper()
		if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error { return index.Index(ctx, tx, space, v) }); err != nil {
			t.Fatal(err)
		}
	}
	for _, r := range rows {
		put(me.Space.ID, r)
	}
	put("other", resource("foreign", "不可见"))
	field := api.CatalogField{Name: "楼层", Type: "choice", Options: []string{"一楼", "二楼"}}
	if _, err = s.Define(reader, api.CatalogDefine{Field: field}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("reader define", err)
	}
	d, err := s.Define(editor, api.CatalogDefine{Field: field})
	if err != nil || d.Revision != 1 {
		t.Fatal(d, err)
	}
	if _, err = s.Define(editor, api.CatalogDefine{Field: field}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale schema", err)
	}
	f := d.Fields[0]
	f.Options = []string{"一楼"}
	if _, err = s.Define(editor, api.CatalogDefine{Revision: 1, Field: f}); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("lost option", err)
	}
	for _, def := range []api.CatalogField{{Name: "关键设备", Type: "tag"}, {Name: "机位", Type: "number"}, {Name: "团队", Type: "text"}} {
		d, err = s.Define(editor, api.CatalogDefine{Revision: d.Revision, Field: def})
		if err != nil {
			t.Fatal(err)
		}
	}
	change := api.CatalogEdit{SchemaRevision: d.Revision, Patch: []api.CatalogValue{
		{Field: f.ID, Value: "二楼"}, {Field: d.Fields[1].ID, Value: "true"}, {Field: d.Fields[2].ID, Value: "0.0"}, {Field: d.Fields[3].ID, Value: "研发组"},
	}}
	for _, r := range rows {
		change.Targets = append(change.Targets, api.CatalogTarget{ID: r.ID, Revision: 1})
	}
	if v, err := s.Preview(reader, change); !errors.Is(err, access.ErrDenied) || len(v) != 0 {
		t.Fatal("reader preview", v, err)
	}
	bad := change
	bad.Targets = []api.CatalogTarget{{ID: "foreign", Revision: 1}}
	if _, err := s.Apply(editor, api.CatalogApply{Change: bad}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("foreign", err)
	}
	for i, v := range []string{"三楼", "false", "NaN", "a\nb"} {
		bad = change
		bad.Patch = []api.CatalogValue{{Field: d.Fields[i].ID, Value: v}}
		if _, err = s.Preview(editor, bad); !errors.Is(err, access.ErrInvalid) {
			t.Fatal("bad value", i, err)
		}
	}
	preview, err := s.Preview(editor, change)
	if err != nil || len(preview) != 3 || len(preview[0].Before) != 0 || preview[2].After[2].Value != "0" {
		t.Fatal("preview", preview, err)
	}
	if _, err = s.Apply(editor, api.CatalogApply{Change: change}); err == nil {
		t.Fatal("unreviewed batch")
	}
	ticket, err := s.Review(editor, api.CatalogReview{Change: change, Proof: operatorProof()})
	if err != nil {
		t.Fatal(err)
	}
	bad = change
	bad.Patch = change.Patch[:1]
	if _, err = s.Apply(editor, api.CatalogApply{Change: bad, Token: ticket.Token}); err == nil {
		t.Fatal("changed batch")
	}
	ticket, err = s.Review(editor, api.CatalogReview{Change: change, Proof: operatorProof()})
	if err != nil {
		t.Fatal(err)
	}
	single := change
	single.Targets = change.Targets[2:]
	single.Patch = change.Patch[:1]
	if _, err = s.Apply(editor, api.CatalogApply{Change: single}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Apply(editor, api.CatalogApply{Change: change, Token: ticket.Token}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale last item", err)
	}
	changed, err := s.Search(editor, api.CatalogQuery{ID: rows[2].ID})
	if err != nil || len(changed.Items) != 1 || changed.Items[0].UpdatedAt == 0 {
		t.Fatal("profile update did not stamp the resource", changed, err)
	}
	page, err := s.Search(reader, api.CatalogQuery{})
	if err != nil || page.Total != 1 || len(page.Profiles) != 1 || page.Profiles[0].Revision != 0 || page.Profiles[0].Editable {
		t.Fatal("partial update or hidden object", page, err)
	}
	change.Targets[2].ProfileRevision = 1
	ticket, err = s.Review(editor, api.CatalogReview{Change: change, Proof: operatorProof()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Apply(editor, api.CatalogApply{Change: change, Token: ticket.Token}); err != nil {
		t.Fatal(err)
	}
	page, err = s.Search(editor, api.CatalogQuery{})
	sameResource := func(got, want api.Resource) bool {
		if got.UpdatedAt <= 0 {
			return false
		}
		want.UpdatedAt = got.UpdatedAt
		return got == want
	}
	if err != nil || !slices.EqualFunc(page.Items, rows, sameResource) || len(page.Profiles) != 3 {
		t.Fatal("identity or capability changed", page, err)
	}
	for _, profile := range page.Profiles {
		if !profile.Editable || !slices.Equal(profile.Values, preview[0].After) {
			t.Fatal(profile)
		}
	}
	var count, batches int
	if err := h.db.Read().QueryRow("SELECT count(*),count(DISTINCT cause) FROM audit_records WHERE action='catalog.edit' AND outcome='ok'").Scan(&count, &batches); err != nil || count != 4 || batches != 2 {
		t.Fatal(count, batches, err)
	}
	if p, err := s.Suggest(reader, api.CatalogQuery{}); err != nil || len(p.Profiles) != 0 || p.Schema != nil {
		t.Fatal("link suggestion included private fields", p, err)
	}
	rows[0].Revision++
	put(me.Space.ID, rows[0])
	single.Targets = []api.CatalogTarget{{ID: "lamp", Revision: 1, ProfileRevision: 1}}
	if _, err := s.Preview(editor, single); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale resource", err)
	}
	single.Targets[0].Revision = 2
	single.Patch = []api.CatalogValue{{Field: f.ID}}
	if v, err := s.Apply(editor, api.CatalogApply{Change: single}); err != nil || len(v) != 1 || len(v[0].After) != 3 {
		t.Fatal("remove one", v, err)
	}
}

func TestCatalogMixedPatchRechecksEntireSelection(t *testing.T) {
	h := featureFixture(t, catalog.Bundle)
	_, admin, _ := h.operator(t, "ownerfields", "catalog.read", "catalog.edit", "catalog.define")
	me, err := h.s.Me(admin)
	if err != nil {
		t.Fatal(err)
	}
	service := index.Service{Runtime: h.runtime()}
	var schema api.CatalogSchema
	for _, f := range []api.CatalogField{{Name: "房间", Type: "text"}, {Name: "淘汰", Type: "tag"}, {Name: "负责人", Type: "text"}, {Name: "巡检", Type: "tag"}} {
		schema, err = service.Define(admin, api.CatalogDefine{Revision: schema.Revision, Field: f})
		if err != nil {
			t.Fatal(err)
		}
	}
	value := func(i int, v string) api.CatalogValue { return api.CatalogValue{Field: schema.Fields[i].ID, Value: v} }
	change := api.CatalogEdit{SchemaRevision: schema.Revision, Patch: []api.CatalogValue{value(0, "东厅"), value(1, ""), value(3, "true")}}
	m, operator := h.account(t, "localeditor")
	role := h.create(t, "分区资料维护", "catalog.read", "catalog.edit")
	var last api.Binding
	var old [][]api.CatalogValue
	for _, id := range []string{"left", "right"} {
		r := resource(id, id)
		if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error { return index.Index(ctx, tx, me.Space.ID, r) }); err != nil {
			t.Fatal(err)
		}
		last = h.bind(t, m, role, r.Scope)
		target := api.CatalogTarget{ID: id, Revision: 1}
		before := []api.CatalogValue{value(0, "西厅"), value(1, "true"), value(2, id)}
		original := api.CatalogEdit{SchemaRevision: schema.Revision, Targets: []api.CatalogTarget{target}, Patch: before}
		if _, err := service.Apply(admin, api.CatalogApply{Change: original}); err != nil {
			t.Fatal(err)
		}
		target.ProfileRevision = 1
		change.Targets = append(change.Targets, target)
		old = append(old, before)
	}
	untouched := func() {
		t.Helper()
		// A successful preview rechecks both old profile revisions as well.
		rows, err := service.Preview(admin, change)
		if err != nil || len(rows) != 2 {
			t.Fatal("partial batch", err, rows)
		}
		for i, row := range rows {
			if !slices.Equal(row.Before, old[i]) {
				t.Fatal("mutation", i, row)
			}
		}
	}
	issue := func() api.CatalogApply {
		t.Helper()
		ticket, err := service.Review(operator, api.CatalogReview{Change: change, Proof: operatorProof()})
		if err != nil {
			t.Fatal(err)
		}
		return api.CatalogApply{Change: change, Token: ticket.Token}
	}
	cancelled := issue()
	if err := h.s.CancelConfirmation(operator, api.CancelTicket{Token: cancelled.Token}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Apply(operator, cancelled); err == nil {
		t.Fatal("cancelled ticket")
	}
	untouched()
	expired := issue()
	h.now = h.now.Add(3 * time.Minute)
	if _, err := service.Apply(operator, expired); err == nil {
		t.Fatal("expired ticket")
	}
	untouched()
	altered := issue()
	altered.Change.Patch = slices.Clone(change.Patch)
	altered.Change.Patch[1] = value(2, "")
	if _, err := service.Apply(operator, altered); err == nil {
		t.Fatal("substituted field")
	}
	untouched()
	revoked := issue()
	if err := h.s.Withdraw(h.admin, withdraw(last)); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Apply(operator, revoked); err == nil {
		t.Fatal("revoked last target")
	}
	untouched()
	ticket, err := service.Review(admin, api.CatalogReview{Change: change, Proof: operatorProof()})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := service.Apply(admin, api.CatalogApply{Change: change, Token: ticket.Token})
	if err != nil || len(rows) != 2 {
		t.Fatal(err, rows)
	}
	for _, row := range rows {
		if !slices.Equal(row.After, []api.CatalogValue{value(0, "东厅"), value(2, row.ID), value(3, "true")}) {
			t.Fatal("target values merged", row)
		}
	}
}

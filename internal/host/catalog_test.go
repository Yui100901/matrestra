package host

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/catalog"
	index "github.com/Yui100901/matrestra/internal/modules/catalog/app"
	"github.com/Yui100901/matrestra/internal/modules/catalog/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func resource(id, name string) api.Resource {
	return api.Resource{Object: api.Object{ID: id, Revision: 1, Scope: api.Scope{Project: "inventory", Environment: "device", Node: id, Object: id}}, Name: name, Kind: "device", Owner: "catalog"}
}

func TestCatalogNamesFollowInspectorReadScope(t *testing.T) {
	h := featureFixture(t, catalog.Bundle)
	reader, user, _ := h.operator(t, "reader", "catalog.read")
	inspector, ctx, _ := h.operator(t, "inspector", "iam.members", "iam.bindings", "iam.roles")
	account, err := h.s.Me(user)
	if err != nil {
		t.Fatal(err)
	}
	a, b := resource("rack-a", "北楼机架"), resource("rack-b", "南楼机架")
	for _, item := range []api.Resource{a, b} {
		if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
			return index.Index(ctx, tx, account.Space.ID, item)
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := h.s.Delegate(h.admin, api.Delegate{MemberID: inspector.ID, Permission: "catalog.read", Scope: item.Scope}); err != nil {
			t.Fatal(err)
		}
	}
	self, err := h.s.Capabilities(user)
	if err != nil || len(self.Objects) != 2 || self.Objects[0].Name == "" || self.Objects[1].Name == "" {
		t.Fatal(self.Objects, err)
	}
	check := func(first string) {
		t.Helper()
		auth, err := h.s.Authorization(ctx)
		if err != nil || len(auth.Targets) != 2 {
			t.Fatal(auth.Targets, err)
		}
		want := map[string]string{a.ID: first, b.ID: ""}
		for _, target := range auth.Targets {
			if target.Name != want[target.ID] {
				t.Fatal("picker", target)
			}
			ref := api.ObjectRef{Module: "catalog", ID: target.ID}
			got, err := h.s.EffectivePermissions(ctx, api.PermissionQuery{MemberID: reader.ID, Target: &ref})
			if err != nil || len(got) != 1 || len(got[0].Objects) != 1 || got[0].Objects[0].Name != want[target.ID] {
				t.Fatal("preview", got, err)
			}
		}
	}
	check("")
	binding := h.bind(t, inspector, h.create(t, "查看北楼", "catalog.read"), a.Scope)
	check(a.Name)
	if err := h.s.Withdraw(h.admin, withdraw(binding)); err != nil {
		t.Fatal(err)
	}
	check("")
}

func TestCatalogFilterBeforeSearchPageAndExport(t *testing.T) {
	h := featureFixture(t, catalog.Bundle)
	_, user := h.account(t, "reader")
	account, err := h.s.Me(user)
	if err != nil {
		t.Fatal(err)
	}
	s := index.Service{Runtime: h.runtime()}
	if h.s.HasObjects() {
		t.Fatal("projection-only provider exposed synthetic endpoints")
	}
	space := account.Space.ID
	put := func(space string, r api.Resource) error {
		return h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
			return index.Index(ctx, tx, space, r)
		})
	}
	visible := resource("sensor-alpha", "West 机架")
	second := resource("sensor-beta", "West 机架")
	hidden := resource("private", "A-private")
	for _, item := range []api.Resource{visible, second, hidden} {
		if err := put(space, item); err != nil {
			t.Fatal(err)
		}
	}
	if err := put("other", resource("private-cross-space", "West 机架")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Search(user, api.CatalogQuery{}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("unassigned", err)
	}
	role := h.create(t, "受限读取", "catalog.read", "catalog.export")
	for _, item := range []api.Resource{visible, second} {
		h.bind(t, account.Member, role, item.Scope)
	}
	acct, err := h.s.Me(user)
	if err != nil || !slices.Contains(acct.Scoped, "catalog.read") || slices.Contains(acct.Permissions, "catalog.read") {
		t.Fatal("scope projected as space", err)
	}
	for _, call := range []func(context.Context, api.CatalogQuery) (api.CatalogPage, error){s.Search, s.Suggest, s.Export} {
		q := api.CatalogQuery{Limit: 1}
		page, err := call(user, q)
		if err != nil || page.Total != 2 || len(page.Items) != 1 || page.Items[0] != visible {
			t.Fatal("first page", page, err)
		}
		q.Keyword = "机架 west"
		q.Offset = 1
		page, err = call(user, q)
		if err != nil || page.Total != 2 || len(page.Items) != 1 || page.Items[0] != second {
			t.Fatal("second page", page, err)
		}
		q = api.CatalogQuery{Keyword: "private"}
		if page, err = call(user, q); err != nil || page.Total != 0 || len(page.Items) != 0 {
			t.Fatal("hidden resource", page, err)
		}
	}
	caps, err := h.s.Capabilities(user)
	if err != nil || len(caps.Objects) != 2 {
		t.Fatal("capabilities", err)
	}
	raw, _ := json.Marshal(caps)
	if strings.Contains(string(raw), hidden.ID) {
		t.Fatal("hidden ID in capabilities")
	}
	stale := visible
	stale.Scope.Node = hidden.ID
	stale.Revision = 2
	if err := put(space, stale); !errors.Is(err, access.ErrConflict) {
		t.Fatal("scope replacement", err)
	}
	if err := put(space, visible); !errors.Is(err, access.ErrConflict) {
		t.Fatal("duplicate revision", err)
	}
	visible.Revision++
	visible.Retired = true
	if err := put(space, visible); err != nil {
		t.Fatal(err)
	}
	visible.Revision++
	visible.Retired = false
	if err := put(space, visible); !errors.Is(err, access.ErrConflict) {
		t.Fatal("resurrected tombstone", err)
	}
	q := api.CatalogQuery{IncludeRetired: true}
	if page, err := s.Search(user, q); err != nil || page.Total != 2 || !page.Items[0].Retired {
		t.Fatal("history", err)
	}
	if page, err := s.Suggest(user, q); err != nil || page.Total != 1 || page.Items[0] != second {
		t.Fatal("retired suggestion", err)
	}
	h.activate(t, "catalog", false)
	if _, err := s.Export(user, q); !errors.Is(err, access.ErrDenied) {
		t.Fatal("disabled export", err)
	}
}

func TestCatalogReferencesRespectSpaceAndRevision(t *testing.T) {
	h := featureFixture(t, catalog.Bundle)
	err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		if err := index.Index(ctx, tx, "A", resource("device", "节点")); err != nil {
			return err
		}
		link := contract.Link{Space: "B", Owner: "jobs", Kind: "plan", ID: "job", Target: "device", Revision: 1}
		if err := index.Link(ctx, tx, link); !errors.Is(err, access.ErrDenied) {
			return errors.New("cross-space link")
		}
		link.Space = "A"
		if err := index.Link(ctx, tx, link); err != nil {
			return err
		}
		if ok, err := index.Referenced(ctx, tx, "A", "device"); err != nil || !ok {
			return errors.New("no inbound reference")
		}
		retired := resource("device", "节点")
		retired.Revision = 2
		retired.Retired = true
		if err := index.Index(ctx, tx, "A", retired); !errors.Is(err, access.ErrConflict) {
			return errors.New("deleted a referenced node")
		}
		link.Revision++
		if err := index.Unlink(ctx, tx, link); !errors.Is(err, access.ErrConflict) {
			return errors.New("wrong revision")
		}
		link.Revision--
		return index.Unlink(ctx, tx, link)
	})
	if err != nil {
		t.Fatal(err)
	}
}

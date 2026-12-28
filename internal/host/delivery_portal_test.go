package host

import (
	"errors"
	"fmt"
	"testing"

	"github.com/Yui100901/matrestra/api"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestDeliveryServicePortal(t *testing.T) {
	h := newTransfers(t, "test")
	project := h.target.ProjectID
	other := h.changeProject(t, api.ProjectChange{Action: "create", Name: "HiddenProject"})
	save := func(item api.ProjectService) api.ProjectService {
		t.Helper()
		v, err := h.svc.ApplyProjectService(h.actor, api.ProjectServiceChange{ProjectService: item})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	item := api.ProjectService{ProjectID: project, Name: "Status", Service: "status", Tags: []string{" West ", "Ops"},
		Addresses: []api.ProjectServiceAddress{{Name: "Portal", URL: "https://app.example.test/"}}}
	a := save(item)
	if len(a.Tags) != 2 || a.Tags[0] != "West" {
		t.Fatal(a)
	}
	hidden := item
	hidden.ProjectID = other.ID
	hidden.Tags = []string{"SecretGroup"}
	save(hidden)
	for i := 0; i < 12; i++ {
		x := item
		x.Service = fmt.Sprintf("other_%02d", i)
		x.Name = "Tool " + x.Service
		save(x)
	}
	member, ctx := h.account(t, "portalreader")
	grant := h.bind(t, member, h.create(t, "Visible project services", "projects.read", "delivery.read", "delivery.artifacts"), projects.Scope(project))
	svc := h.svc
	query := func(q api.PortalQuery) api.PortalPage {
		t.Helper()
		page, err := svc.Portal(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		return page
	}
	if page := query(api.PortalQuery{}); page.Total != 13 || len(page.Items) != 12 || len(page.Projects) != 1 || len(page.Tags) != 2 || page.Items[0].Favorite {
		t.Fatal("scope and page", page)
	}
	if page := query(api.PortalQuery{Offset: 12}); len(page.Items) != 1 || page.Items[0].Service != "other_11" {
		t.Fatal("next", page)
	}
	if page := query(api.PortalQuery{ProjectID: other.ID}); page.Total != 0 {
		t.Fatal("forbidden", page)
	}
	if page := query(api.PortalQuery{Search: "sTaTus", Tag: "West"}); page.Total != 1 || page.Items[0].Service != item.Service {
		t.Fatal("filter", page)
	}
	star := api.PortalFavorite{ProjectID: project, Service: item.Service, Revision: a.Revision, Favorite: true}
	if _, err := svc.Favorite(ctx, star); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Favorite(ctx, star); err != nil {
		t.Fatal("duplicate", err)
	}
	if page := query(api.PortalQuery{Favorites: true}); page.Total != 1 || !page.Items[0].Favorite {
		t.Fatal(page)
	}
	if page, err := svc.Portal(h.actor, api.PortalQuery{Favorites: true}); err != nil || page.Total != 0 {
		t.Fatal("another member", err)
	}
	a.Name = "Changed"
	a = save(a)
	if _, err := svc.Favorite(ctx, star); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale", err)
	}
	a.Remove = true
	save(a)
	a = save(item)
	if page := query(api.PortalQuery{Favorites: true}); page.Total != 0 {
		t.Fatal("retired pin leaked", page)
	}
	star.Revision = a.Revision
	if _, err := svc.Favorite(ctx, star); err != nil {
		t.Fatal(err)
	}
	if err := h.s.Withdraw(h.admin, withdraw(grant)); err != nil {
		t.Fatal(err)
	}
	if page := query(api.PortalQuery{}); page.Total != 0 || len(page.Projects) != 0 || len(page.Tags) != 0 {
		t.Fatal("revoke", page)
	}
	if _, err := svc.Favorite(ctx, star); !errors.Is(err, access.ErrDenied) {
		t.Fatal("lost grant", err)
	}
}

package host

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestProjectCollectionMachineVisibility(t *testing.T) {
	h := newTransfers(t, "test")
	h.service.DeliveryCards = h.svc.ProjectCards
	h.enqueue(t)
	h.worker.Cycle(t.Context())
	activity := func() string {
		t.Helper()
		page, err := h.service.Search(h.actor, api.ProjectQuery{Cards: true, Keyword: h.target.ProjectID})
		if err != nil || page.Total != 1 || page.Items[0].Card.Delivery == nil {
			t.Fatal(page, err)
		}
		return page.Items[0].Card.Delivery.LatestKind
	}
	if activity() != "deployment" {
		t.Fatal("authorized deployment missing")
	}
	h.svc.Use = func(context.Context, *sql.Tx, access.Subject, api.ProjectUse) error { return access.ErrDenied }
	if activity() != "" {
		t.Fatal("machine grant changed")
	}
}

func TestProjectCollectionServiceMatch(t *testing.T) {
	h := newTransfers(t, "test")
	h.service.MatchServices = h.svc.MatchServices
	id := h.target.ProjectID
	for _, profile := range []api.ProjectService{
		{ProjectID: id, Service: h.target.Service, Name: "运营查验", Tags: []string{"分拣站"}, Addresses: []api.ProjectServiceAddress{{Name: "交接台", URL: "https://example.test/status"}}},
		{ProjectID: id, Service: "other", Name: "普通服务"},
	} {
		if _, err := h.svc.ApplyProjectService(h.actor, api.ProjectServiceChange{ProjectService: profile}); err != nil {
			t.Fatal(err)
		}
	}
	_, reader, _ := h.operator(t, "reader", "projects.read", "delivery.read")
	search := func(ctx context.Context, keyword, filter string, want int) *api.ProjectServiceMatch {
		t.Helper()
		page, err := h.service.Search(ctx, api.ProjectQuery{Cards: true, Keyword: keyword, Filter: filter})
		if err != nil || page.Total != want || len(page.Items) != want {
			t.Fatal(keyword, filter, page, err)
		}
		if want == 0 {
			return nil
		}
		match := page.Items[0].Card.Match
		if match == nil || match.Service != h.target.Service || match.Name != "运营查验" {
			t.Fatal(keyword, match)
		}
		return match
	}
	for _, term := range []string{"运营查验", "分拣站", "交接台", "EXAMPLE.Test/status"} {
		search(h.actor, term, "", 1)
		search(reader, term, "", 0)
	}
	search(h.actor, "", "abnormal", 0)
	h.loseReceipt(t, "activate")
	if match := search(h.actor, "交接台", "abnormal", 1); match.Issue != "review" {
		t.Fatal(match)
	}
	search(h.actor, "普通服务", "abnormal", 0)
	search(reader, "", "abnormal", 0)
	h.svc.Use = func(context.Context, *sql.Tx, access.Subject, api.ProjectUse) error { return access.ErrDenied }
	search(h.actor, "", "abnormal", 0)
	search(h.actor, "交接台", "", 1)
}

func TestProjectCollectionDelivery(t *testing.T) {
	h := newTransfers(t, "test")
	h.service.DeliveryCards = h.svc.ProjectCards
	h.builderBookmark(t)
	id := h.target.ProjectID
	other := h.changeProject(t, api.ProjectChange{Action: "create", Name: "unrelated"})
	m, one := h.account(t, "cardreviewer")
	h.bind(t, m, h.create(t, "只看项目", "projects.read"), projects.Scope(other.ID))
	bind := h.bind(t, m, h.create(t, "可见单个项目交付", "projects.read", "delivery.read", "delivery.artifacts"), projects.Scope(id))
	_, read, _ := h.operator(t, "cardreader", "projects.read", "delivery.read")
	cards := func(ctx context.Context) *api.ProjectDeliveryCard {
		t.Helper()
		page, err := h.service.Search(ctx, api.ProjectQuery{Cards: true})
		if err != nil {
			t.Fatal(err)
		}
		var card *api.ProjectDeliveryCard
		for _, p := range page.Items {
			if p.ID == id {
				card = p.Card.Delivery
			} else if ctx == one && p.Card.Delivery != nil {
				t.Fatal("cross-project delivery", p.ID)
			}
		}
		return card
	}
	if v := cards(one); v == nil || v.Repositories != 1 || v.LatestKind != "" {
		t.Fatal("preview", v)
	}
	ref := h.enqueue(t)
	h.worker.Cycle(t.Context())
	if v := cards(one); v == nil || v.LatestKind != "deployment" || v.LatestStatus != "success" || v.LatestAt == 0 {
		t.Fatal(v)
	}
	if v := cards(read); v == nil || v.Repositories != 1 || v.LatestKind != "" {
		t.Fatal("unauthorized deployment", v)
	}
	if v := cards(h.ctx); v != nil {
		t.Fatal("no delivery grant", v)
	}
	raw, _ := json.Marshal(cards(one))
	for _, s := range []string{ref.ID, h.file.ID, h.target.Machine.Target, "local", "fingerprint"} {
		if s != "" && strings.Contains(string(raw), s) {
			t.Fatal("unexpected metadata", s)
		}
	}
	if err := h.s.Withdraw(h.admin, withdraw(bind)); err != nil {
		t.Fatal(err)
	}
	if cards(one) != nil || h.sends != 1 || h.switches != 1 {
		t.Fatal("revoked or side effect")
	}
}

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

func TestProjectCollectionServiceMatches(t *testing.T) {
	h := newTransfers(t, "test")
	main := h.target.ProjectID
	other := h.changeProject(t, api.ProjectChange{Action: "create", Name: "Extra workspace"})
	reader, ctx := h.account(t, "servicefinder")
	role := h.create(t, "可见项目与服务", "projects.read", "delivery.read", "delivery.artifacts")
	first := h.bind(t, reader, role, projects.Scope(main))
	h.bind(t, reader, h.create(t, "只读其他项目", "projects.read", "delivery.read"), projects.Scope(other.ID))
	save := func(v api.ProjectService) api.ProjectService {
		t.Helper()
		out, err := h.svc.ApplyProjectService(h.actor, api.ProjectServiceChange{ProjectService: v})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	const url = "https://edge.example.test/orders"
	orders := api.ProjectService{ProjectID: main, Service: "checkout", Name: "收银", Tags: []string{"Retail"},
		Addresses: []api.ProjectServiceAddress{{Name: "支付入口", URL: url}}}
	orders = save(orders)
	save(api.ProjectService{ProjectID: main, Service: "stock", Name: "库存", Tags: []string{"Retail"}})
	save(api.ProjectService{ProjectID: other.ID, Service: "private", Name: "其他服务", Tags: []string{"Retail", "DoNotReveal"},
		Addresses: []api.ProjectServiceAddress{{Name: "其他位置", URL: url}}})
	h.service.DeliveryCards = h.svc.ProjectCards
	h.service.ServiceMatches = func(ctx context.Context, tx *sql.Tx, a access.Subject, q projects.ServiceQuery) (map[string]*api.ProjectServiceMatch, error) {
		return h.svc.ProjectMatches(ctx, tx, a, q, func(value string) bool { return value == url })
	}
	search := func(ctx context.Context, keyword, filter string, offset, want int) *api.ProjectServiceMatch {
		t.Helper()
		page, err := h.service.Search(ctx, api.ProjectQuery{Cards: true, Keyword: keyword, Filter: filter, Offset: offset, Limit: 1})
		if err != nil || page.Total != want || len(page.Items) != min(1, max(0, want-offset)) {
			t.Fatal(keyword, filter, page, err)
		}
		raw, _ := json.Marshal(page)
		for _, hidden := range []string{url, "DoNotReveal", "支付入口"} {
			if strings.Contains(string(raw), hidden) {
				t.Fatal("unneeded address or tags in card")
			}
		}
		if len(page.Items) == 0 {
			return nil
		}
		return page.Items[0].Card.Match
	}
	for _, term := range []string{"cHeckOuT", "收银", "支付入口", "EDGE.example.TEST/ord"} {
		if got := search(ctx, term, "", 0, 1); got == nil || got.Count != 1 || got.Service != "checkout" || got.Name != "收银" {
			t.Fatal(term, got)
		}
	}
	if got := search(ctx, "retail", "", 0, 1); got == nil || got.Count != 2 {
		t.Fatal(got)
	}
	search(ctx, "DoNotReveal", "", 0, 0)
	search(ctx, "retail", "", 1, 1)
	search(h.actor, "retail", "", 1, 2)
	search(ctx, "库存", "unhealthy", 0, 0)
	for _, term := range []string{"", "retail", main} {
		if got := search(ctx, term, "unhealthy", 0, 1); got == nil || got.Service != "checkout" || got.Count != 1 {
			t.Fatal(term, got)
		}
	}
	if page, err := h.service.Search(ctx, api.ProjectQuery{Keyword: "retail"}); err != nil || page.Total != 0 {
		t.Fatal("plain picker changed", page, err)
	}
	orders.Remove = true
	save(orders)
	search(ctx, "checkout", "", 0, 0)
	search(ctx, "", "unhealthy", 0, 0)
	if err := h.s.Withdraw(h.admin, withdraw(first)); err != nil {
		t.Fatal(err)
	}
	search(ctx, "retail", "", 0, 0)
}

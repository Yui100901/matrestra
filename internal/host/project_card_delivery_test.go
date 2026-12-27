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

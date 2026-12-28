package host

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ai"
	assistant "github.com/Yui100901/matrestra/internal/modules/ai/app"
	"github.com/Yui100901/matrestra/internal/modules/ai/model"
	"github.com/Yui100901/matrestra/internal/modules/vault"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestAssistantCatalogAdministration(t *testing.T) {
	lab := featureFixture(t, vault.Bundle, ai.Bundle)
	_, admin, _ := lab.operator(t, "catalog", "ai.use", "ai.manage", "ai.catalog")
	_, priority, _ := lab.operator(t, "editor", "ai.use", "ai.manage")
	_, reader, _ := lab.operator(t, "reader", "ai.use")
	base, _ := model.New("", nil)
	s := &assistant.Service{Runtime: lab.runtime(), Models: base}
	item := api.AssistantEndpoint{ID: "primary", Model: "one", Endpoint: "https://models.example/v1/chat/completions", TimeoutMS: 5000, Adapter: model.Chat}
	change := api.AssistantCatalogChange{Catalog: base.Revision(), Action: "add", Item: item}
	if _, err := s.Catalog(priority); !errors.Is(err, access.ErrDenied) {
		t.Fatal("priority permission gained endpoint control", err)
	}
	if _, err := s.ReviewCatalog(priority, change); !errors.Is(err, access.ErrDenied) {
		t.Fatal("missing catalog authority", err)
	}
	save := func() api.AssistantCatalog {
		t.Helper()
		ticket, err := s.ReviewCatalog(admin, change)
		if err != nil {
			t.Fatal("review", err)
		}
		in := api.AssistantCatalogApply{Change: change, Token: ticket.Token}
		modified := in
		modified.Change.Item.Model = "another"
		if _, err := s.ApplyCatalog(admin, modified); err == nil {
			t.Fatal("substitution accepted")
		}
		saved, err := s.ApplyCatalog(admin, in)
		if err != nil {
			t.Fatal("save", err)
		}
		if _, err = s.ApplyCatalog(admin, in); err == nil {
			t.Fatal("ticket replay")
		}
		change.Catalog = saved.Catalog
		return saved
	}
	first := save()
	me, err := lab.s.Me(admin)
	if err != nil {
		t.Fatal(err)
	}
	if err := lab.db.View(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		for space, want := range map[string]int{me.Space.ID: 1, "other": 0} {
			if count, err := s.ModelCount(ctx, tx, space); err != nil || count != want {
				t.Fatal("diagnostic count", space, count, err)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(first.Models) != 1 || first.Models[0].Version != 0 || first.Models[0].Installed || first.Models[0].Target == "" || len(s.Models.Models()) != 0 {
		t.Fatal("online model", first)
	}
	settings, err := s.ModelSettings(reader)
	if err != nil || settings.State != "disabled" || settings.Available[0].Target != "" || settings.Available[0].Host != "" || settings.Available[0].Model != "" {
		t.Fatal("unprivileged projection", settings, err)
	}
	order := settings.Order
	order.IDs = []string{"primary"}
	order = saveAIOrder(t, s, priority, order)
	change.Action = "edit"
	change.Item.Endpoint = "https://replacement.example/chat"
	if _, err = s.ReviewCatalog(admin, change); !errors.Is(err, access.ErrConflict) {
		t.Fatal("live model replaced", err)
	}
	replacement := change.Item
	change.Action = "add"
	change.Item.ID = "backup"
	saved := save()
	settings, err = s.ModelSettings(reader)
	if err != nil || settings.State != "configured" || !slices.Equal(settings.Order.IDs, order.IDs) || settings.Order.Catalog != saved.Catalog {
		t.Fatal("adding backup disabled primary")
	}
	order = settings.Order
	order.IDs = []string{"backup"}
	saveAIOrder(t, s, priority, order)
	change.Item = replacement
	change.Action = "edit"
	saved = save()
	if saved.Models[1].ID != "primary" || saved.Models[1].Target == first.Models[0].Target {
		t.Fatal("endpoint reused authorization")
	}
	change.Item = api.AssistantEndpoint{ID: "primary"}
	change.Action = "remove"
	if got := save(); len(got.Models) != 1 || got.Models[0].ID != "backup" {
		t.Fatal(got)
	}
	if _, err = s.ReviewOrder(priority, api.AssistantOrderReview{Order: settings.Order}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale priority accepted", err)
	}
}

func TestAssistantCatalogConnectionAndRotation(t *testing.T) {
	h := bindAssistant(t, featureFixture(t, vault.Bundle, ai.Bundle), func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(data), "ping") || strings.Contains(string(data), "执行图") {
			t.Error("test request contained business context")
		}
		assistantReply(w, "private-test-output")
	}, "ai.manage", "ai.catalog")
	data, err := h.Catalog(h.caller)
	if err != nil || !data.Models[0].Installed || data.Models[0].Version != 1 {
		t.Fatal(data, err)
	}
	test := api.AssistantModelTest{ID: "primary", Catalog: data.Catalog}
	state, err := h.TestModel(h.caller, test)
	raw, _ := json.Marshal(state)
	if err != nil || state.State != "ok" || state.Version != 1 || strings.Contains(string(raw), "private-test-output") || h.hits.Load() != 1 {
		t.Fatal("probe", state, err)
	}
	h.credential(t, api.VaultChange{Action: "rotate", ID: h.primary.ID, Revision: h.primary.Revision}, "rotated-test-key")
	if _, err = h.TestModel(h.caller, test); err == nil || h.hits.Load() != 1 {
		t.Fatal("rotation reused old credential")
	}
	if _, err = h.ReviewCatalog(h.caller, api.AssistantCatalogChange{Catalog: data.Catalog, Action: "remove", Item: api.AssistantEndpoint{ID: "primary"}}); err == nil {
		t.Fatal("removed installation preset")
	}
}

package host

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ai"
	assistant "github.com/Yui100901/matrestra/internal/modules/ai/app"
	"github.com/Yui100901/matrestra/internal/modules/ai/model"
	"github.com/Yui100901/matrestra/internal/modules/vault"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func saveAIOrder(t *testing.T, s *assistant.Service, ctx context.Context, order api.AssistantOrder) api.AssistantOrder {
	t.Helper()
	impact, err := s.OrderPreview(ctx, order)
	if err != nil {
		t.Fatal(err)
	}
	in := api.AssistantOrderReview{Order: order}
	if impact.RequiresProof {
		in.Proof = operatorProof()
	}
	ticket, err := s.ReviewOrder(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := s.ApplyOrder(ctx, api.AssistantOrderApply{Order: order, Token: ticket.Token})
	if err != nil {
		t.Fatal(err)
	}
	return saved
}

func TestAssistantOrderReview(t *testing.T) {
	h := featureFixture(t, vault.Bundle, ai.Bundle)
	_, operator, _ := h.operator(t, "models", "ai.use", "ai.manage")
	_, reader, _ := h.operator(t, "user", "ai.use")
	s := &assistant.Service{Runtime: h.runtime()}
	settings, err := s.ModelSettings(reader)
	if err != nil || settings.State != "invalid" || len(settings.Available) != 0 {
		t.Fatal(settings, err)
	}
	s.Models, err = model.New(`[
 {"id":"east","model":"one","endpoint":"https://primary.example/chat","timeoutMs":500},
 {"id":"west","model":"two","endpoint":"https://other.example/chat","timeoutMs":500}
 ]`, nil)
	if err != nil {
		t.Fatal(err)
	}
	settings, err = s.ModelSettings(reader)
	if err != nil || settings.State != "disabled" || len(settings.Available) != 2 || settings.Catalog == "" {
		t.Fatal(settings, err)
	}
	order := settings.Order
	order.IDs = []string{"west", "east"}
	review := api.AssistantOrderReview{Order: order, Proof: operatorProof()}
	if _, err = s.ReviewOrder(reader, review); !errors.Is(err, access.ErrDenied) {
		t.Fatal(err)
	}
	for _, ids := range [][]string{{"west", "west"}, {"unknown"}, nil} {
		invalid := review
		invalid.Order.IDs = ids
		if _, err = s.ReviewOrder(operator, invalid); !errors.Is(err, access.ErrInvalid) {
			t.Fatal(ids, err)
		}
	}
	ticket, err := s.ReviewOrder(operator, review)
	if err != nil {
		t.Fatal(err)
	}
	altered := api.AssistantOrderApply{Order: order, Token: ticket.Token}
	altered.Order.IDs = []string{"east", "west"}
	if _, err = s.ApplyOrder(operator, altered); !errors.Is(err, access.ErrConflict) {
		t.Fatal("order substitution", err)
	}
	saved := saveAIOrder(t, s, operator, order)
	if saved.Revision != 1 || !slices.Equal(saved.IDs, order.IDs) {
		t.Fatal(saved)
	}
	if _, err = s.ReviewOrder(operator, review); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale update", err)
	}
	settings, err = s.ModelSettings(reader)
	if err != nil || settings.State != "configured" || settings.Order.Revision != 1 {
		t.Fatal(settings, err)
	}
	for _, m := range settings.Available {
		if m.Host != "" || m.Target != "" || m.Model != "" {
			t.Fatal("catalog details exposed without management permission")
		}
	}
	settings, err = s.ModelSettings(operator)
	if err != nil || settings.Available[1].Host == "" || settings.Available[1].Target == "" {
		t.Fatal("missing credentials guidance", err)
	}
	prior := settings.Available[1].Target
	s.Models, err = model.New(`[{"id":"west","model":"two","endpoint":"https://new.example/chat","timeoutMs":500}]`, nil)
	if err != nil {
		t.Fatal(err)
	}
	settings, err = s.ModelSettings(operator)
	if err != nil || settings.State != "stale" || settings.Available[0].Target == prior {
		t.Fatal("endpoint switch", settings, err)
	}
	saved.IDs = []string{}
	saved.Catalog = settings.Catalog
	if saveAIOrder(t, s, operator, saved).Revision != 2 {
		t.Fatal("disable failed")
	}
}

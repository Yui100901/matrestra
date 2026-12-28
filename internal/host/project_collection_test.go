package host

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestProjectCollection(t *testing.T) {
	h := newProjectLab(t)
	s := h.service
	a := h.changeProject(t, api.ProjectChange{Action: "create", Name: "alpha", Description: "说明"})
	b := h.workspace(t, "beta")
	h.now = h.now.Add(time.Minute)
	a = h.changeProject(t, api.ProjectChange{Action: "edit", ProjectID: a.ID, Revision: a.Revision, Name: "alpha", Description: "已更新"})
	if a.Description != "已更新" || a.UpdatedAt != h.now.UnixMilli() {
		t.Fatal(a)
	}
	calls := 0
	s.DeliveryCards = func(_ context.Context, _ *sql.Tx, _ access.Subject, ids []string) (map[string]*api.ProjectDeliveryCard, error) {
		calls++
		if len(ids) != 1 || ids[0] != a.ID {
			t.Fatalf("provider saw non-page IDs: %v", ids)
		}
		return map[string]*api.ProjectDeliveryCard{a.ID: {Repositories: 2}}, nil
	}
	page, err := s.Search(h.ctx, api.ProjectQuery{Cards: true, Order: "updated", Limit: 1})
	if err != nil || page.Total != 2 || len(page.Items) != 1 || calls != 1 {
		t.Fatal(page, err, calls)
	}
	item := page.Items[0]
	if item.ID != a.ID || item.Description != a.Description || item.UpdatedAt != a.UpdatedAt ||
		item.Card == nil || item.Card.Environments != 0 || item.Card.Delivery == nil || item.Card.Delivery.Repositories != 2 {
		t.Fatal(item)
	}
	plain, err := s.Search(h.ctx, api.ProjectQuery{Keyword: strings.ToUpper(a.ID)})
	if err != nil || plain.Total != 1 || plain.Items[0].ID != a.ID || plain.Items[0].Card != nil || calls != 1 {
		t.Fatal(plain, err)
	}
	s.DeliveryCards = nil
	for _, q := range []api.ProjectQuery{{Cards: true, Filter: "configured"}, {Cards: true, Offset: 1}, {Cards: true, Limit: 1, Order: "name_desc"}} {
		page, err = s.Search(h.ctx, q)
		if err != nil || len(page.Items) != 1 || page.Items[0].ID != b.ProjectID || page.Items[0].Card.Environments != 1 || page.Items[0].Card.Delivery != nil {
			t.Fatal(q, page, err)
		}
	}
	for _, q := range []api.ProjectQuery{{Order: "bogus"}, {Filter: "bogus"}} {
		if _, err = s.Search(h.ctx, q); !errors.Is(err, access.ErrInvalid) {
			t.Fatal(q, err)
		}
	}
	duplicate := api.ProjectChange{Action: "create", Name: "beta", DistinctName: true}
	if _, err = s.Apply(h.ctx, api.ApplyProject{Change: duplicate}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("duplicate", err)
	}
	if _, err = s.Apply(h.ctx, api.ApplyProject{Change: api.ProjectChange{Action: "create", Name: "bad", Description: strings.Repeat("文", 501)}}); !errors.Is(err, access.ErrInvalid) {
		t.Fatal(err)
	}
	m, one, _ := h.operator(t, "collectionreader", "projects.create")
	h.bind(t, m, h.create(t, "仅读取甲", "projects.read"), projects.Scope(a.ID))
	page, err = s.Search(one, api.ProjectQuery{Cards: true, Filter: "empty"})
	if err != nil || page.Total != 1 || page.Items[0].ID != a.ID {
		t.Fatal(page, err)
	}
	page, err = s.Search(one, api.ProjectQuery{Cards: true, Keyword: b.ProjectID})
	if err != nil || page.Total != 0 || len(page.Items) != 0 {
		t.Fatal("hidden match", page, err)
	}
	if _, err = s.Apply(one, api.ApplyProject{Change: duplicate}); err != nil {
		t.Fatal("invisible names must not conflict", err)
	}
}

func TestProjectCollectionServicePagination(t *testing.T) {
	h := newProjectLab(t)
	one := h.workspace(t, "alpha")
	two := h.workspace(t, "beta")
	h.workspace(t, "gamma")
	h.service.MatchServices = func(_ context.Context, _ *sql.Tx, _ access.Subject, terms map[string]string, abnormal bool) (map[string]api.ProjectServiceMatch, error) {
		if terms[one.ProjectID] != "site" || terms[two.ProjectID] != "site" || abnormal {
			t.Fatal(terms)
		}
		return map[string]api.ProjectServiceMatch{one.ProjectID: {Service: "alpha"}, two.ProjectID: {Service: "beta"}}, nil
	}
	page, err := h.service.Search(h.ctx, api.ProjectQuery{Cards: true, Keyword: "SiTe", Offset: 1, Limit: 1})
	if err != nil || page.Total != 2 || len(page.Items) != 1 || page.Items[0].ID != two.ProjectID || page.Items[0].Card.Match.Service != "beta" {
		t.Fatal(page, err)
	}
}

func TestProjectCollectionParallelCreation(t *testing.T) {
	h := newProjectLab(t)
	change := api.ProjectChange{Action: "create", Name: "并发创建", DistinctName: true}
	done := make(chan error, 2)
	for range 2 {
		go func() { _, err := h.service.Apply(h.ctx, api.ApplyProject{Change: change}); done <- err }()
	}
	first, second := <-done, <-done
	if first != nil {
		first, second = second, first
	}
	if first != nil || !errors.Is(second, access.ErrConflict) {
		t.Fatal(first, second)
	}
	page, err := h.service.Search(h.ctx, api.ProjectQuery{Keyword: change.Name})
	if err != nil || page.Total != 1 {
		t.Fatal(page, err)
	}
	change.DistinctName = false
	p := h.changeProject(t, change)
	if p.ID == page.Items[0].ID {
		t.Fatal("an explicitly allowed namesake must be a separate project")
	}
}

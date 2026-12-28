package host

import (
	"errors"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestDeliveryServiceRegistration(t *testing.T) {
	h := newTransfers(t, "test", "delivery.configure")
	c := h.actor
	ref := api.ProjectRef{ID: h.target.ProjectID}
	s := h.svc
	product, err := s.ApplyProductDefinition(c, api.ProductDefinition{ProjectID: ref.ID, Product: api.BuildProduct{Name: "bundle", Kind: "file", Path: "out/app"}})
	if err != nil {
		t.Fatal(err)
	}
	v := api.ProjectService{ProjectID: ref.ID, Name: "Database", Service: "db", ServiceType: "DOCKER_SERVICE", Description: "Internal", Products: []string{"bundle"},
		Repositories: []api.ServiceRepository{{Alias: "app", Path: "services/db"}},
		Addresses:    []api.ProjectServiceAddress{{Name: "Office", URL: "https://db.example.test"}, {Name: "Status", URL: "http://[::1]:81/ready"}}}
	save := func(v api.ProjectService) (api.ProjectService, error) {
		return s.ApplyProjectService(c, api.ProjectServiceChange{ProjectService: v})
	}
	for _, r := range []struct {
		repos []api.ServiceRepository
		want  error
	}{
		{[]api.ServiceRepository{{Alias: "outside", Path: "."}}, access.ErrConflict},
		{[]api.ServiceRepository{{Alias: "app", Path: "../outside"}}, access.ErrInvalid},
		{[]api.ServiceRepository{{Alias: "app"}, {Alias: "app", Path: "src"}}, access.ErrInvalid},
	} {
		x := v
		x.Repositories = r.repos
		if _, err := save(x); !errors.Is(err, r.want) {
			t.Fatalf("service repository %v: %v", r.repos, err)
		}
	}
	machine := h.target.Machine
	req := api.ProjectServiceChange{ProjectService: v, Machine: &machine, RequestID: "8482afba-6834-423f-aeac-ba926dcf41e1"}
	req.Products = []string{"unknown"}
	if v, err := s.SaveProjectService(c, req); !errors.Is(err, access.ErrConflict) || v.FirstTargetID != "" {
		t.Fatal("missing product", err)
	}
	initial, err := s.Targets(c, ref)
	if err != nil || len(initial.Targets) != 1 || len(initial.Services) != 0 {
		t.Fatal("instance was not rolled back", err)
	}
	req.Products = v.Products
	registered, err := s.SaveProjectService(c, req)
	if err != nil || registered.Revision != 1 {
		t.Fatal("first save", err)
	}
	if _, err = s.ApplyProjectService(c, req); !errors.Is(err, access.ErrConflict) {
		t.Fatal("retry", err)
	}
	page, err := s.Targets(c, ref)
	if err != nil || len(page.Services) != 1 || len(page.Targets) != 2 {
		t.Fatal("readback", err)
	}
	service := page.Services[0]
	if len(service.Repositories) != 1 || service.Repositories[0] != v.Repositories[0] {
		t.Fatal("repository link not preserved", service.Repositories)
	}
	if service.ServiceType != v.ServiceType || service.Description != "Internal" || len(service.Products) != 1 || service.Products[0] != "bundle" ||
		len(service.Addresses) != 2 || service.Addresses[1].Name != "Status" {
		t.Fatal("profile not preserved", service)
	}
	instance := page.Targets[0]
	if instance.Service != "db" {
		instance = page.Targets[1]
	}
	if instance.Service != "db" || instance.Path != "/srv/releases/db" || instance.Machine != machine || registered.FirstTargetID != instance.ID {
		t.Fatal("machine mismatch")
	}
	product.Remove = true
	if _, err = s.ApplyProductDefinition(c, product); !errors.Is(err, access.ErrConflict) {
		t.Fatal("used product detached", err)
	}
	service.Remove = true
	if _, err = save(service); !errors.Is(err, access.ErrConflict) {
		t.Fatal("bound service removed", err)
	}
	detach := instance.DeployConfig
	detach.Remove = true
	if _, err = s.ApplyTarget(c, api.TargetApply{Config: detach}); err == nil {
		t.Fatal("detached without confirmation")
	}
	ticket, err := s.ReviewTarget(c, api.TargetReview{Config: detach})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.ApplyTarget(c, api.TargetApply{Config: detach, Token: ticket.Token}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.PreviewTarget(c, instance.DeployConfig); !errors.Is(err, access.ErrConflict) {
		t.Fatal("detached instance resurrected", err)
	}
	if _, err = save(service); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ApplyProductDefinition(c, product); err != nil {
		t.Fatal(err)
	}
	v.Products = nil
	recreated, err := save(v)
	if err != nil || recreated.Revision <= service.Revision+1 {
		t.Fatal("monotone revision", err)
	}
	if _, err = save(registered.ProjectService); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale revision", err)
	}
	if h.sends != 0 || h.switches != 0 {
		t.Fatal("registration must not deploy")
	}
}

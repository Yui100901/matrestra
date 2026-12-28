package host

import (
	"errors"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestProjectProductDefinitions(t *testing.T) {
	h := newTransfers(t, "test", "delivery.configure")
	s, ctx := h.svc, h.actor
	ref := api.ProjectRef{ID: h.set.ProjectID}
	in := api.ProductDefinition{ProjectID: ref.ID, Product: api.BuildProduct{Name: "app_web", Path: "dist/web", Kind: "directory"}, Description: "网页静态目录"}
	d, err := s.ApplyProductDefinition(ctx, in)
	if err != nil || d.Revision != 1 {
		t.Fatal("register", err)
	}
	page, err := s.ProductDefinitions(ctx, ref)
	if err != nil || !page.CanManage || len(page.Items) != 1 || page.Items[0] != d {
		t.Fatal("list", err)
	}
	if _, err = s.ApplyProductDefinition(ctx, in); !errors.Is(err, access.ErrConflict) {
		t.Fatal("duplicate", err)
	}
	bad := d
	bad.Product.Path = "../web"
	if _, err = s.ApplyProductDefinition(ctx, bad); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("escaping path", err)
	}
	edit := d
	edit.Product.Path = "dist/app"
	edit, err = s.ApplyProductDefinition(ctx, edit)
	if err != nil || edit.Revision != 2 {
		t.Fatal("edit", err)
	}
	edit.Remove = true
	if _, err = s.ApplyProductDefinition(ctx, edit); err != nil {
		t.Fatal("remove", err)
	}
	if page, err = s.ProductDefinitions(ctx, ref); err != nil || len(page.Items) != 0 {
		t.Fatal("removed yet visible", err)
	}
	d2, err := s.ApplyProductDefinition(ctx, in)
	if err != nil || d2.Revision != 4 {
		t.Fatal("recreate", err)
	}
	if _, err = s.ApplyProductDefinition(ctx, d); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale edit", err)
	}
	if _, err = s.ProductDefinitions(ctx, api.ProjectRef{ID: "another-project"}); err == nil {
		t.Fatal("read foreign project")
	}
}

func TestProjectProductReadOnly(t *testing.T) {
	h := newTransfers(t, "test")
	in := api.ProductDefinition{ProjectID: h.set.ProjectID, Product: api.BuildProduct{Name: "web", Path: "dist/web", Kind: "file"}}
	if _, err := h.svc.ApplyProductDefinition(h.actor, in); !errors.Is(err, access.ErrDenied) {
		t.Fatal("reader saved definition", err)
	}
	p, err := h.svc.ProductDefinitions(h.actor, api.ProjectRef{ID: h.set.ProjectID})
	if err != nil || p.CanManage || len(p.Items) != 0 {
		t.Fatal("projection", err)
	}
}

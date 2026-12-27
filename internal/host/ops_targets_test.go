package host

import (
	"errors"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestOpsSavedTargetsArePersonalAndDoNotDispatch(t *testing.T) {
	h := operations(t)
	_, a, _ := h.operator(t, "targets", "ops.read", "nodes.read")
	_, other, _ := h.operator(t, "other", "ops.read", "nodes.read")
	in := api.OpsSavedTarget{Name: "web", Tags: []string{"east", "web"}, Include: []string{"a"}, Exclude: []string{"b"}}
	if _, err := h.svc.SaveTarget(h.actor, in); !errors.Is(err, access.ErrDenied) {
		t.Fatal("without node permission", err)
	}
	bad := in
	bad.Exclude = []string{"a"}
	if _, err := h.svc.SaveTarget(a, bad); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("include and exclude", err)
	}
	v, err := h.svc.SaveTarget(a, in)
	if err != nil || v.ID == "" || v.Revision != 1 {
		t.Fatal(v, err)
	}
	page, err := h.svc.List(a)
	if err != nil || len(page.SavedTargets) != 1 || page.SavedTargets[0].ID != v.ID {
		t.Fatal(page.SavedTargets, err)
	}
	page, err = h.svc.List(other)
	if err != nil || len(page.SavedTargets) != 0 {
		t.Fatal("peer read", err)
	}
	v.Name = "east servers"
	updated, err := h.svc.SaveTarget(a, v)
	if err != nil || updated.Revision != 2 {
		t.Fatal(updated, err)
	}
	v.Remove = true
	if _, err := h.svc.SaveTarget(a, v); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale delete", err)
	}
	updated.Remove = true
	if _, err := h.svc.SaveTarget(other, updated); !errors.Is(err, access.ErrConflict) {
		t.Fatal("peer delete", err)
	}
	if _, err := h.svc.SaveTarget(a, updated); err != nil {
		t.Fatal("delete", err)
	}
	page, err = h.svc.List(a)
	if err != nil || len(page.SavedTargets)+len(page.Plans)+len(page.Runs)+len(h.calls) > 0 {
		t.Fatal("removal or dispatch", err)
	}
}

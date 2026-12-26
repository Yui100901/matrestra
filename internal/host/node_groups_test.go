package host

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/catalog"
	"github.com/Yui100901/matrestra/internal/modules/nodes"
	inventory "github.com/Yui100901/matrestra/internal/modules/nodes/app"
	"github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func saveGroup(t *testing.T, s *inventory.Service, ctx context.Context, g api.NodeGroup) api.NodeGroup {
	t.Helper()
	ticket, err := s.GroupReview(ctx, api.NodeGroupReview{Group: g, Proof: operatorProof()})
	if err != nil {
		t.Fatal("review", err)
	}
	out, err := s.GroupSave(ctx, api.SaveNodeGroup{Group: g, Token: ticket.Token})
	if err != nil {
		t.Fatal("save", err)
	}
	return out
}
func approveTargets(t *testing.T, s *inventory.Service, ctx context.Context, id string) {
	t.Helper()
	ticket, err := s.ApprovalReview(ctx, api.FreezeReview{ID: id, Proof: operatorProof()})
	if err != nil {
		t.Fatal("review targets", err)
	}
	if err := s.Approve(ctx, api.ApproveGroup{ID: id, Token: ticket.Token}); err != nil {
		t.Fatal("approve targets", err)
	}
}

func TestInventoryGroupsFreezeAndRecheck(t *testing.T) {
	h := featureFixture(t, catalog.Bundle, nodes.Bundle)
	s := nodeService(h)
	_, owner, _ := h.operator(t, "planner", "nodes.types", "nodes.create", "nodes.define", "nodes.read", "nodes.manage", "nodes.groups", "nodes.approve")
	_, reviewer, binding := h.operator(t, "reviewer", "nodes.read", "nodes.approve")
	ty := nodeType(t, s, owner, "开关")
	a, b := addNode(t, s, owner, ty, "灯"), addNode(t, s, owner, ty, "电源")
	first := api.NodePlacement{ID: a.ID, Revision: 1, SceneRole: "space_admin"}
	second := api.NodePlacement{ID: b.ID, Revision: 1, SceneRole: "备机"}
	g := saveGroup(t, s, owner, api.NodeGroup{Name: "会议室", Members: []api.NodePlacement{first}})
	if g.ID == "" || g.Revision != 1 {
		t.Fatal(g)
	}
	if _, err := s.GroupPreview(owner, api.NodeGroup{Name: g.Name, Members: []api.NodePlacement{first, first}}); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("duplicate", err)
	}
	retire := api.NodeChange{ID: a.ID, Revision: 1, Action: "retire"}
	if v, err := s.Preview(owner, retire); err != nil || !v.Referenced {
		t.Fatal("missing reference", err)
	}
	if _, err := s.Review(owner, api.NodeReview{Change: retire, Proof: operatorProof()}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("deleted member", err)
	}
	snap, err := s.Freeze(owner, g)
	if err != nil || !snap.Mine || !slices.Equal(snap.HighRisk, []string{a.ID}) {
		t.Fatal(snap, err)
	}
	if effect, err := s.Preview(owner, retire); err != nil || len(effect.Groups) != 1 || effect.Groups[0].ID != g.ID ||
		effect.Groups[0].Snapshots != 1 || effect.CatalogReference {
		t.Fatal("visible group and matching freeze missing", effect, err)
	}
	validate := func(id string, want error) {
		t.Helper()
		v, err := s.Validate(owner, api.FreezeRef{ID: id})
		if !errors.Is(err, want) || want != nil && v.ID != "" || want == nil && v.ID != id {
			t.Fatal("validation", err, want)
		}
	}
	validate(snap.ID, access.ErrDenied)
	if _, err := s.ApprovalReview(owner, api.FreezeReview{ID: snap.ID, Proof: operatorProof()}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("self approval", err)
	}
	if v, err := s.Snapshots(reviewer, api.NodeRef{ID: g.ID}); err != nil || len(v) != 1 || v[0].Mine {
		t.Fatal("pending", err)
	}
	approveTargets(t, s, reviewer, snap.ID)
	validate(snap.ID, nil)
	if _, err := s.Validate(reviewer, api.FreezeRef{ID: snap.ID}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("borrowed approval", err)
	}
	next := g
	next.Members = []api.NodePlacement{second, first}
	impact, err := s.GroupPreview(owner, next)
	if err != nil || !slices.Equal(impact.Added, []string{b.ID}) || len(impact.HighRisk) != 2 {
		t.Fatal(impact, err)
	}
	old, err := s.GroupReview(owner, api.NodeGroupReview{Group: next, Proof: operatorProof()})
	if err != nil {
		t.Fatal(err)
	}
	updated := saveGroup(t, s, owner, next)
	if updated.Revision != 2 {
		t.Fatal(updated)
	}
	if _, err := s.GroupSave(owner, api.SaveNodeGroup{Group: next, Token: old.Token}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale preview", err)
	}
	if _, err := s.Freeze(owner, g); !errors.Is(err, access.ErrConflict) {
		t.Fatal("outdated list", err)
	}
	validate(snap.ID, access.ErrConflict)
	current, err := s.Freeze(owner, updated)
	if err != nil {
		t.Fatal(err)
	}
	validate(current.ID, access.ErrDenied)
	approveTargets(t, s, reviewer, current.ID)
	validate(current.ID, nil)
	if err := h.s.Withdraw(h.admin, withdraw(binding)); err != nil {
		t.Fatal(err)
	}
	validate(current.ID, access.ErrDenied)
	// Scene assignments do not create human permission or reveal hidden peers.
	viewer, limited, _ := h.operator(t, "partial", "nodes.groups")
	h.bind(t, viewer, h.create(t, "单灯", "nodes.read", "nodes.manage"), contract.Scope(a))
	if effect, err := s.Preview(limited, retire); err != nil || !effect.Referenced || len(effect.Groups) != 0 {
		t.Fatal("exposed group with hidden peer", err)
	}
	if groups, err := s.Groups(limited); err != nil || len(groups) != 0 {
		t.Fatal("partial visibility", groups, err)
	}
	if _, err := s.GroupPreview(limited, api.NodeGroup{ID: updated.ID, Name: g.Name, Revision: 2, Members: []api.NodePlacement{first}}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("overwrite", err)
	}
	if _, err := s.GroupPreview(limited, api.NodeGroup{Name: "跨域", Members: []api.NodePlacement{second}}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("hidden member", err)
	}
	updated.Retired = true
	updated.Members = []api.NodePlacement{}
	saveGroup(t, s, owner, updated)
	if impact, err := s.Preview(owner, retire); err != nil || impact.Referenced {
		t.Fatal("dangling reference", err)
	}
}

func TestInventoryNormalTargetsStaleOnNodeChange(t *testing.T) {
	h := featureFixture(t, catalog.Bundle, nodes.Bundle)
	s := nodeService(h)
	_, owner, _ := h.operator(t, "planner", "nodes.types", "nodes.create", "nodes.define", "nodes.read", "nodes.manage", "nodes.groups")
	ty := sampleType("开关")
	ty.Schema.Actions[0].Risk = "normal"
	ty, err := s.Publish(owner, api.PublishNodeType{Definition: ty})
	if err != nil {
		t.Fatal(err)
	}
	a := addNode(t, s, owner, ty, "灯")
	g := saveGroup(t, s, owner, api.NodeGroup{Name: "会议室", Members: []api.NodePlacement{{ID: a.ID, Revision: 1}}})
	snap, err := s.Freeze(owner, g)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Validate(owner, api.FreezeRef{ID: snap.ID}); err != nil {
		t.Fatal(err)
	}
	v, err := s.Detail(owner, api.NodeRef{ID: a.ID})
	if err != nil {
		t.Fatal(err)
	}
	change := api.NodeChange{Action: "update", ID: a.ID, Revision: 1, Name: "新灯", TypeID: a.TypeID, Version: a.Version, Endpoints: v.Endpoints}
	ticket, err := s.Review(owner, api.NodeReview{Change: change, Proof: operatorProof()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Save(owner, api.SaveNode{Change: change, Token: ticket.Token}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Validate(owner, api.FreezeRef{ID: snap.ID}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("node changed", err)
	}
	if _, err := s.Freeze(owner, g); !errors.Is(err, access.ErrConflict) {
		t.Fatal("node revision", err)
	}
}

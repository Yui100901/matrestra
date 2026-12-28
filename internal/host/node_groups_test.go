package host

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/catalog"
	"github.com/Yui100901/matrestra/internal/modules/iam/app"
	"github.com/Yui100901/matrestra/internal/modules/nodes"
	inventory "github.com/Yui100901/matrestra/internal/modules/nodes/app"
	"github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func saveGroup(t *testing.T, s *inventory.Service, ctx context.Context, g api.NodeGroup) api.NodeGroup {
	t.Helper()
	ticket, err := s.GroupReview(ctx, api.NodeGroupReview{Group: g})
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
	description := "白班维护"
	g := saveGroup(t, s, owner, api.NodeGroup{Name: "会议室", Description: &description, Members: []api.NodePlacement{first}})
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
	if _, err := s.Review(owner, api.NodeReview{Change: retire}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("deleted member", err)
	}
	legacy := g
	legacy.Description = nil
	snap, err := s.Freeze(owner, legacy)
	if err != nil || !snap.Mine || !slices.Equal(snap.HighRisk, []string{a.ID}) ||
		snap.Group.Description == nil || *snap.Group.Description != description {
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
	old, err := s.GroupReview(owner, api.NodeGroupReview{Group: next})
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
	if p, err := s.Preview(owner, change); err != nil || !p.Frozen || !p.RequiresConfirmation {
		t.Fatal("missing live snapshot", err)
	}
	if _, err := s.Save(owner, api.SaveNode{Change: change}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("renamed a frozen target without confirmation", err)
	}
	ticket, err := s.Review(owner, api.NodeReview{Change: change})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Freeze(owner, g); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Save(owner, api.SaveNode{Change: change, Token: ticket.Token}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("additional snapshot was not rechecked", err)
	}
	ticket, err = s.Review(owner, api.NodeReview{Change: change})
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

func TestInventoryGroupDescription(t *testing.T) {
	h := featureFixture(t, catalog.Bundle, nodes.Bundle)
	s := nodeService(h)
	_, actor, _ := h.operator(t, "editor", "nodes.read", "nodes.manage", "nodes.groups")
	note := "  夜间只读\n联系值班组  "
	g, err := s.GroupSave(actor, api.SaveNodeGroup{Group: api.NodeGroup{Name: "外网接入", Servers: true,
		Description: &note, Members: []api.NodePlacement{}}})
	if err != nil || g.Description == nil || *g.Description != strings.TrimSpace(note) {
		t.Fatal("description not saved", err)
	}
	g.Description = nil
	g.Name = "外网服务"
	g, err = s.GroupSave(actor, api.SaveNodeGroup{Group: g})
	if err != nil || g.Description == nil || *g.Description != strings.TrimSpace(note) {
		t.Fatal("old client discarded description", err)
	}
	same := strings.TrimSpace(note)
	g.Description = &same
	if _, err = s.GroupPreview(actor, g); !errors.Is(err, access.ErrConflict) {
		t.Fatal("equivalent text counted as a revision", err)
	}
	for _, invalid := range []string{"a\x00b", strings.Repeat("字", 501)} {
		g.Description = &invalid
		if _, err = s.GroupPreview(actor, g); !errors.Is(err, access.ErrInvalid) {
			t.Fatal("invalid description accepted", err)
		}
	}
	empty := ""
	g.Description = &empty
	if preview, err := s.GroupPreview(actor, g); err != nil || preview.RequiresConfirmation {
		t.Fatal("description-only edit changed membership", err)
	}
	if _, err = s.GroupSave(actor, api.SaveNodeGroup{Group: g}); err != nil {
		t.Fatal(err)
	}
	rows, err := s.Groups(actor)
	if err != nil || len(rows) != 1 || rows[0].Description != nil || rows[0].Revision != 3 {
		t.Fatal("description did not clear", err)
	}
}

func TestInventoryGroupChangesAndLegacyTickets(t *testing.T) {
	h := featureFixture(t, catalog.Bundle, nodes.Bundle)
	s := nodeService(h)
	_, actor, grant := h.operator(t, "editor", "nodes.types", "nodes.define", "nodes.create", "nodes.read", "nodes.manage", "nodes.groups")
	ty := nodeType(t, s, actor, "开关")
	a := addNode(t, s, actor, ty, "开关一")
	first := api.NodePlacement{ID: a.ID, Revision: 1, SceneRole: "主开关"}
	group := api.NodeGroup{Name: "客厅", Members: []api.NodePlacement{first}}
	blockDirect := func(g api.NodeGroup) api.NodeGroupImpact {
		t.Helper()
		p, err := s.GroupPreview(actor, g)
		if err != nil || !p.RequiresConfirmation {
			t.Fatal("missing impact", err)
		}
		if _, err := s.GroupSave(actor, api.SaveNodeGroup{Group: g}); !errors.Is(err, access.ErrDenied) {
			t.Fatal("group change without ticket", err)
		}
		return p
	}
	if p := blockDirect(group); !slices.Equal(p.Added, []string{a.ID}) || !slices.Equal(p.HighRisk, p.Added) {
		t.Fatal("added targets")
	}
	ticket, err := s.GroupReview(actor, api.NodeGroupReview{Group: group, RequestID: nodeCreationKey})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.GroupSave(actor, api.SaveNodeGroup{Group: group, Token: ticket.Token}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("removed creation key", err)
	}
	other := group
	note := "非原始提交"
	other.Description = &note
	if _, err = s.GroupSave(actor, api.SaveNodeGroup{Group: other, Token: ticket.Token, RequestID: nodeCreationKey}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("changed description after confirmation", err)
	}
	group, err = s.GroupSave(actor, api.SaveNodeGroup{Group: group, Token: ticket.Token, RequestID: nodeCreationKey})
	if err != nil {
		t.Fatal(err)
	}
	d, err := s.Detail(actor, api.NodeRef{ID: a.ID})
	if err != nil {
		t.Fatal(err)
	}
	rename := api.NodeChange{Action: "update", ID: a.ID, Revision: 1, Name: "开关二", TypeID: ty.ID, Version: 1, Endpoints: d.Endpoints}
	// A live group without a frozen target follows a direct rename.
	if _, err := s.Save(actor, api.SaveNode{Change: rename}); err != nil {
		t.Fatal("rename", err)
	}
	group.Name = "走廊"
	if _, err := s.GroupSave(actor, api.SaveNodeGroup{Group: group}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale group member", err)
	}
	group.Members[0].Revision++
	if group, err = s.GroupSave(actor, api.SaveNodeGroup{Group: group}); err != nil {
		t.Fatal("pure group rename", err)
	}
	group.Members[0].SceneRole = "备开关"
	if p := blockDirect(group); !slices.Equal(p.Reassigned, []string{a.ID}) {
		t.Fatal("missing changed role")
	}
	group = saveGroup(t, s, actor, group)
	group.Members = []api.NodePlacement{}
	if p := blockDirect(group); !slices.Equal(p.Removed, []string{a.ID}) {
		t.Fatal("missing removals")
	}
	group = saveGroup(t, s, actor, group)
	group.Retired = true
	blockDirect(group)
	ticket, err = s.GroupReview(actor, api.NodeGroupReview{Group: group})
	if err != nil {
		t.Fatal(err)
	}
	if err = h.s.CancelConfirmation(actor, api.CancelTicket{Token: ticket.Token}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.GroupSave(actor, api.SaveNodeGroup{Group: group, Token: ticket.Token}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("cancelled retirement", err)
	}
	legacy := api.NodeGroup{Name: "空组", Members: []api.NodePlacement{}}
	ack, err := s.GroupReview(actor, api.NodeGroupReview{Group: legacy, Proof: api.Proof{Password: "unused"}})
	if err != nil {
		t.Fatal(err)
	}
	input := api.SaveNodeGroup{Group: legacy, Token: ack.Token}
	if _, err = s.GroupSave(actor, input); err != nil {
		t.Fatal(err)
	}
	if _, err = s.GroupSave(actor, input); !errors.Is(err, access.ErrDenied) {
		t.Fatal("reused optional ticket", err)
	}
	ticket, err = s.GroupReview(actor, api.NodeGroupReview{Group: group})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.s.Withdraw(h.admin, withdraw(grant)); err != nil {
		t.Fatal(err)
	}
	if _, err = s.GroupSave(actor, api.SaveNodeGroup{Group: group, Token: ticket.Token}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("revoked group action", err)
	}
}

func TestInventoryApprovalNeedsIndependentCurrentFactor(t *testing.T) {
	h := featureFixture(t, catalog.Bundle, nodes.Bundle)
	s := nodeService(h)
	_, owner, _ := h.operator(t, "planner", "nodes.types", "nodes.define", "nodes.create", "nodes.read", "nodes.manage", "nodes.groups", "nodes.approve")
	_, reviewer, _ := h.operator(t, "witness", "nodes.read", "nodes.manage", "nodes.groups", "nodes.approve")
	ty := nodeType(t, s, owner, "开关")
	n := addNode(t, s, owner, ty, "客厅")
	g := saveGroup(t, s, owner, api.NodeGroup{Name: "客厅", Members: []api.NodePlacement{{ID: n.ID, Revision: n.Revision}}})
	freeze := func() api.FrozenGroup {
		t.Helper()
		v, err := s.Freeze(owner, g)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	a, b := freeze(), freeze()
	if err := h.s.ConfigureAuthenticator(h.keyFor(t, app.AuthenticatorKey)); err != nil {
		t.Fatal(err)
	}
	factor, err := h.s.BeginAuthenticator(reviewer, operatorProof())
	if err != nil {
		t.Fatal(err)
	}
	code := func() string {
		t.Helper()
		v, err := totp.GenerateCode(factor.Secret, h.now)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if err := h.s.EnableAuthenticator(reviewer, api.ActivateAuthenticator{Code: code()}); err != nil {
		t.Fatal(err)
	}
	proof := api.FreezeReview{ID: a.ID, Proof: operatorProof()}
	if ticket, err := s.ApprovalReview(reviewer, proof); !errors.Is(err, access.ErrDenied) || ticket.Token != "" {
		t.Fatal("missing code", err)
	}
	h.now = h.now.Add(30 * time.Second)
	proof.Proof.Code = code()
	// Creating a group and acknowledging an edit must not spend the code.
	empty, err := s.GroupSave(reviewer, api.SaveNodeGroup{Group: api.NodeGroup{Name: "灯组", Members: []api.NodePlacement{}}})
	if err != nil {
		t.Fatal(err)
	}
	empty.Members = g.Members
	ticket, err := s.GroupReview(reviewer, api.NodeGroupReview{Group: empty, Proof: proof.Proof})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Approve(reviewer, api.ApproveGroup{ID: a.ID, Token: ticket.Token}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("approved with impact ticket", err)
	}
	if _, err := s.GroupSave(reviewer, api.SaveNodeGroup{Group: empty, Token: ticket.Token}); err != nil {
		t.Fatal(err)
	}
	ticket, err = s.ApprovalReview(reviewer, proof)
	if err != nil {
		t.Fatal("approve with fresh code", err)
	}
	if t2, err := s.ApprovalReview(reviewer, proof); !errors.Is(err, access.ErrDenied) || t2.Token != "" {
		t.Fatal("code reuse", err)
	}
	if err := s.Approve(reviewer, api.ApproveGroup{ID: b.ID, Token: ticket.Token}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("changed snapshot", err)
	}
	input := api.ApproveGroup{ID: a.ID, Token: ticket.Token}
	if err := s.Approve(reviewer, input); err != nil {
		t.Fatal(err)
	}
	if err := s.Approve(reviewer, input); !errors.Is(err, access.ErrDenied) {
		t.Fatal("replayed approval", err)
	}
	if _, err := s.Validate(owner, api.FreezeRef{ID: a.ID}); err != nil {
		t.Fatal("missing eligibility", err)
	}
	if _, err := s.Validate(owner, api.FreezeRef{ID: b.ID}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("approval crossed snapshots", err)
	}
}

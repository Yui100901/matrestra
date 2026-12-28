package host

import (
	"errors"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/catalog"
	"github.com/Yui100901/matrestra/internal/modules/nodes"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestSpaceLifecycleWithdrawsPendingFreeze(t *testing.T) {
	h := featureFixture(t, catalog.Bundle, nodes.Bundle)
	space, actor := h.scheduledSpace(t)
	s := nodeService(h)
	ty := nodeType(t, s, actor, "开关")
	node := addNode(t, s, actor, ty, "灯")
	group := saveGroup(t, s, actor, api.NodeGroup{Name: "房间", Members: []api.NodePlacement{{ID: node.ID, Revision: node.Revision, SceneRole: "开关"}}})
	old, err := s.Freeze(actor, group)
	if err != nil || len(old.HighRisk) != 1 {
		t.Fatal(old, err)
	}
	if status := h.spaceStatus(t, space.ID); status.Work.Approvals != 1 {
		t.Fatal(status)
	}
	if status := h.moveSpace(t, space.ID, "pause"); status.Work.Approvals != 0 || !status.CanArchive {
		t.Fatal(status)
	}
	if items, err := s.List(actor); err != nil || len(items) != 1 {
		t.Fatal("stored directory unavailable", items, err)
	}
	h.moveSpace(t, space.ID, "resume")
	if _, err := s.Validate(actor, api.FreezeRef{ID: old.ID}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("old request remained usable", err)
	}
	if pending, err := s.Snapshots(actor, api.NodeRef{ID: group.ID}); err != nil || len(pending) != 0 {
		t.Fatal("old approval resurfaced", pending, err)
	}
	if fresh, err := s.Freeze(actor, group); err != nil || fresh.ID == old.ID {
		t.Fatal(fresh, err)
	}
}

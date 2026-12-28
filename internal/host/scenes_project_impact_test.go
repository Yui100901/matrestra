//go:build iot || rooms || flows || complete

package host

import (
	"errors"
	"slices"
	"testing"

	"github.com/Yui100901/matrestra/api"
	scenes "github.com/Yui100901/matrestra/internal/modules/scenes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func (h *roomLab) checkDeletionChanged(t *testing.T, before api.ProjectImpact, approved api.ApplyProject) {
	t.Helper()
	if _, err := h.service.Review(h.ctx, api.ProjectReview{Change: approved.Change, Stamp: before.Stamp}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("scene change after preview", err)
	}
	if _, err := h.service.Apply(h.ctx, approved); !errors.Is(err, access.ErrConflict) {
		t.Fatal("scene change after confirmation", err)
	}
}

func TestSceneProjectDeletionWithoutResourceLinks(t *testing.T) {
	h := roomFixture(t, nil)
	_, limited, _ := h.operator(t, "projects_only", "projects.read", "projects.manage")
	del := api.ProjectChange{Action: "delete", ProjectID: h.area.ProjectID, Revision: h.area.Revision}
	layout := h.layout(t, nil, nil, nil)
	empty, approved := h.prepare(t, del)
	first := h.room(t, layout, "独立场景")
	visible, err := h.service.Preview(h.ctx, del)
	if err != nil || visible.Blocked || !slices.Equal(visible.Scenes, []string{first.ID}) || len(visible.References) != 0 {
		t.Fatal("project deletion did not identify the affected scene", visible, err)
	}
	if !slices.Equal(visible.SceneDetails, []api.ProjectSceneImpact{{ID: first.ID, Name: first.Name, Environment: first.Environment}}) {
		t.Fatal("scene label or environment missing", visible)
	}
	h.checkDeletionChanged(t, empty, approved)
	hidden, err := h.service.Preview(limited, del)
	if err != nil || hidden.Blocked || len(hidden.Scenes) != 0 || len(hidden.SceneDetails) != 0 {
		t.Fatal("scene exposed to project-only member", hidden, err)
	}
	limitedApproval, err := h.service.Review(limited, api.ProjectReview{Change: del, Stamp: hidden.Stamp})
	if err != nil {
		t.Fatal(err)
	}
	before, approved := h.prepare(t, del)
	first.Name = "修改后的场景"
	current := h.change(t, api.SceneChange{Action: "bind", Instance: &first}).Instance
	h.checkDeletionChanged(t, before, approved)
	if _, err := h.service.Apply(limited, api.ApplyProject{Change: del, Token: limitedApproval.Token}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("hidden update must still invalidate confirmation", err)
	}
	before, approved = h.prepare(t, del)
	h.change(t, api.SceneChange{Action: "retire", Instance: current})
	h.checkDeletionChanged(t, before, approved)
	active := h.room(t, layout, "仍在使用")
	before, approved = h.prepare(t, del)
	if before.Blocked || !slices.Equal(before.Scenes, []string{active.ID}) {
		t.Fatal("retired scene included", before)
	}
	h.area = h.workspace(t, "其他项目")
	h.room(t, h.layout(t, nil, nil, nil), "仍在使用")
	// Changes to an unrelated project cannot interrupt this confirmation.
	if deleted, err := h.service.Apply(h.ctx, approved); err != nil || !deleted.Retired || deleted.ID != del.ProjectID {
		t.Fatal("unrelated scene changed a valid deletion", err)
	}
	if _, err := h.service.Detail(h.ctx, api.ProjectRef{ID: h.area.ProjectID}); err != nil {
		t.Fatal("unrelated project", err)
	}
}

func TestSceneProjectDeletionScopedVisibility(t *testing.T) {
	h := roomFixture(t, nil)
	who, limited, _ := h.operator(t, "partial", "projects.read", "projects.manage")
	del := api.ProjectChange{Action: "delete", ProjectID: h.area.ProjectID, Revision: h.area.Revision}
	layout := h.layout(t, nil, nil, nil)
	a := h.room(t, layout, "同名")
	b := h.room(t, layout, "同名")
	want := []string{a.ID, b.ID}
	slices.Sort(want)
	all, err := h.service.Preview(h.ctx, del)
	if err != nil || all.Blocked || !slices.Equal(all.Scenes, want) {
		t.Fatal("same-name instances", all, err)
	}
	binding := h.bind(t, who, h.create(t, "单个场景", "scenes.read"), scenes.Scope(b))
	check := func(ids ...string) {
		t.Helper()
		impact, err := h.service.Preview(limited, del)
		if err != nil || impact.Blocked || !slices.Equal(impact.Scenes, ids) || impact.Scenes == nil {
			t.Fatal("wrong project scene projection", impact, err)
		}
	}
	check(b.ID)
	h.activate(t, "scenes", false)
	check()
	h.activate(t, "scenes", true)
	check(b.ID)
	if err := h.s.Withdraw(h.admin, withdraw(binding)); err != nil {
		t.Fatal(err)
	}
	check()
}

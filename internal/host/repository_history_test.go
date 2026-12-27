package host

import (
	"errors"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestProjectRepositoryHistory(t *testing.T) {
	h := newDelivery(t)
	project := h.set.ProjectID
	old := fixtureGit(t, h.dir, "rev-parse", "HEAD")
	fixtureGit(t, h.dir, "tag", "release")
	fixtureGit(t, h.dir, "branch", "stable")
	head := commitSource(t, h.dir, "new")
	input := api.RepoRef{ProjectID: project, Revision: h.set.Revision, Choices: []api.RepoChoice{{Alias: "app", Kind: "branch", Ref: "stable", Commit: old}}}
	_, other, _ := h.operator(t, "reader", "projects.read", "delivery.read", "delivery.checkout")
	if _, err := h.svc.Lock(other, input); !errors.Is(err, access.ErrDenied) {
		t.Fatal("switching branches without permission", err)
	}
	for _, bad := range []api.RepoChoice{
		{Alias: "unknown", Kind: "branch", Ref: "main", Commit: head},
		{Alias: "app", Kind: "branch", Ref: "/tmp", Commit: head},
		{Alias: "app", Kind: "branch", Ref: "main"},
		{Alias: "app", Kind: "sha", Ref: head, Commit: old},
	} {
		v := input
		v.Choices = []api.RepoChoice{bad}
		if _, err := h.svc.Lock(h.actor, v); !errors.Is(err, access.ErrInvalid) {
			t.Fatal("accepted invalid selection", bad, err)
		}
	}
	stale := input
	stale.Choices = []api.RepoChoice{{Alias: "app", Kind: "branch", Ref: "main", Commit: old}}
	if _, err := h.svc.Lock(h.actor, stale); !errors.Is(err, access.ErrConflict) {
		t.Fatal("moved ref", err)
	}
	locked, err := h.svc.Lock(h.actor, input)
	if err != nil || len(locked.Pins) != 1 || locked.Pins[0].Kind != "branch" || locked.Pins[0].Ref != "stable" || locked.Pins[0].Commit != old {
		t.Fatal("frozen selection", err, locked.Pins)
	}
	page, err := h.svc.Repositories(h.actor, api.ProjectRef{ID: project})
	if err != nil || page.Set.Revision != h.set.Revision || page.Set.Items[0].Ref != "main" || len(page.Locks) != 1 {
		t.Fatal("mutated configuration", err)
	}
	in := api.RepoHistoryQuery{ProjectID: project, ID: locked.ID, ForRun: true}
	result, err := h.svc.RepositoryHistory(h.actor, in)
	if err != nil || len(result.Items) != 1 || result.Items[0].ID != locked.ID {
		t.Fatal("history", err, result)
	}
	hidden, err := h.svc.RepositoryHistory(other, in)
	if err != nil || len(hidden.Items) != 0 {
		t.Fatal("offered another member's lock", err)
	}
	h.configure(t, h.set)
	prior, err := h.svc.RepositoryHistory(h.actor, in)
	if err != nil || len(prior.Items) != 0 {
		t.Fatal("offered stale lock", err)
	}
	in.ForRun = false
	prior, err = h.svc.RepositoryHistory(h.actor, in)
	if err != nil || len(prior.Items) != 1 {
		t.Fatal("lost historical record", err)
	}
}

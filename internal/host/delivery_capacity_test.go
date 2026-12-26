package host

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/modules/delivery/gitstore"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestDeliveryCapacityLock(t *testing.T) {
	h := newDelivery(t)
	ref := api.RepoRef{ProjectID: h.set.ProjectID, Revision: h.set.Revision}
	locked, err := h.svc.Lock(h.actor, ref)
	if err != nil || locked.Files == nil || *locked.Files != 1 {
		t.Fatal("recorded file count", err)
	}
	// Even a sub-limit payload can cause an oversized tar.
	commitSource(t, h.dir, strings.Repeat("x", domain.MaxSourceBytes-1535))
	_, err = h.svc.Lock(h.actor, ref)
	var limit *gitstore.CapacityError
	if !errors.As(err, &limit) || limit.Check.Code != "source_bytes" || *limit.Check.Used != domain.MaxSourceBytes+512 || limit.Check.AtLeast {
		t.Fatal("lock threshold", err)
	}
	page, err := h.svc.Repositories(h.actor, api.ProjectRef{ID: ref.ProjectID})
	if err != nil || len(page.Locks) != 1 || page.Locks[0].ID != locked.ID {
		t.Fatal("failed lock persisted", err)
	}
}

func TestDeliveryCapacityIsolationAndInventory(t *testing.T) {
	h := newDelivery(t, "delivery.artifacts", "delivery.migrate")
	q := api.DeliveryCapacityQuery{ProjectID: h.set.ProjectID}
	n := int64(4097)
	q.Estimate = api.DeliveryEstimate{SourceFiles: &n, Products: []api.OutputEstimate{{}}}
	result, err := h.svc.Capacity(h.actor, q)
	if err != nil || !result.Blocked || !result.Checks[1].Blocked {
		t.Fatal("source files", result, err)
	}
	page, err := h.svc.Repositories(h.actor, api.ProjectRef{ID: q.ProjectID})
	if err != nil || len(page.Locks) != 0 {
		t.Fatal("estimate must not lock", err)
	}
	unknown := q
	unknown.ProjectID = "missing-project"
	if result, err := h.svc.Capacity(h.actor, unknown); err == nil || len(result.Checks) != 0 {
		t.Fatal("must not return results for a missing project", err)
	}
	_, denied, _ := h.operator(t, "limited", "projects.read")
	if _, err := h.svc.Capacity(denied, q); !errors.Is(err, access.ErrDenied) {
		t.Fatal("delivery.read required", err)
	}
	prior := sampleJob("measurement", "BUILD_ONLY")
	prior.Estimate = &q.Estimate
	c := api.MigrationChange{MigrationRef: api.MigrationRef{ProjectID: q.ProjectID}, Action: "save", Inventory: &prior}
	v := h.migrate(t, h.actor, c)
	if !slices.Contains(v.Blockers, "capacity") {
		t.Fatal(v.Blockers)
	}
	stored, err := h.svc.MigrationDetail(h.actor, v.MigrationRef)
	if err != nil || stored.Capacity == nil || !stored.Capacity.Blocked || *stored.Capacity.Checks[1].Used != 4097 {
		t.Fatal("snapshot", err)
	}
	n = 4096
	for _, note := range []string{"repository", "delivery"} {
		prior.Facts[4].Note = note
		c.MigrationRef = v.MigrationRef
		v = h.migrate(t, h.actor, c)
		if v.Capacity == nil || v.Capacity.Blocked != (note == "delivery") || slices.Contains(domain.InventoryBlockers(v.Inventory), "capacity") != v.Capacity.Blocked {
			t.Fatal(note, v.Capacity)
		}
	}
	n = -1
	if _, err = h.svc.Capacity(h.actor, q); !errors.Is(err, access.ErrInvalid) || domain.ValidInventory(prior) {
		t.Fatal("negative estimate", err)
	}
}

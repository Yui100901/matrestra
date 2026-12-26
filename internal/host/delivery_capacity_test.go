package host

import (
	"errors"
	"slices"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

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

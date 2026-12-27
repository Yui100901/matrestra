package host

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/blob"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestDeliveryCapacityLock(t *testing.T) {
	h := newDelivery(t)
	ref := api.RepoRef{ProjectID: h.set.ProjectID, Revision: h.set.Revision}
	locked, err := h.svc.Lock(h.actor, ref)
	if err != nil || locked.Files == nil || *locked.Files != 1 {
		t.Fatal("recorded file count", err)
	}
	const size = (17 << 20) + 1
	commitSource(t, h.dir, strings.Repeat("x", size))
	next, err := h.svc.Lock(h.actor, ref)
	if err != nil || next.Bytes <= size || next.Digest == locked.Digest || next.Files == nil || *next.Files != 1 {
		t.Fatal("large lock", next, err)
	}
	page, err := h.svc.Repositories(h.actor, api.ProjectRef{ID: ref.ProjectID})
	if err != nil || len(page.Locks) != 2 {
		t.Fatal("lock history", err)
	}
	me, err := h.s.Me(h.actor)
	if err != nil {
		t.Fatal(err)
	}
	// The fixture clock is frozen. Same-time locks sort by random ID.
	for _, want := range []api.RepoLock{locked, next} {
		if !slices.ContainsFunc(page.Locks, func(v api.RepoLock) bool { return v.ID == want.ID && v.Digest == want.Digest }) {
			t.Fatal("missing lock")
		}
		var ref []byte
		if err := h.db.Read().QueryRowContext(t.Context(), "SELECT content FROM delivery_locks WHERE space_id=? AND id=?", me.Space.ID, want.ID).Scan(&ref); err != nil {
			t.Fatal(err)
		}
		r, err := (blob.Key{Space: me.Space.ID, ID: want.ID}).Open(t.Context(), h.db, ref)
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.New()
		n, err := io.Copy(sum, r)
		_ = r.Close()
		if err != nil || n != want.Bytes || fmt.Sprintf("%x", sum.Sum(nil)) != want.Digest {
			t.Fatal("lock changed", n, err)
		}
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

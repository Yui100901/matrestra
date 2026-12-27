package host

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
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
	q := api.DeliveryCapacityQuery{ProjectID: ref.ProjectID, LockID: next.ID, Estimate: api.DeliveryEstimate{SourceFilesExact: "999"}}
	report, err := h.svc.Capacity(h.actor, q)
	if err != nil || report.Blocked || report.Source != "lock" || report.SampledAt == 0 || report.LockedAt != next.CreatedAt || *report.Checks[0].Used != next.Bytes || *report.Checks[1].Used != 1 {
		t.Fatal("lock measurement", report, err)
	}
	q.LockID = "missing"
	if report, err = h.svc.Capacity(h.actor, q); !errors.Is(err, access.ErrConflict) || len(report.Checks) != 0 {
		t.Fatal("unknown lock", err)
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
	if err != nil || result.Blocked || result.Checks[1].Blocked || result.ProductCount != 1 || result.SampledAt == 0 || result.Source != "manual" {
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
	if slices.Contains(v.Blockers, "capacity") || v.Capacity == nil || v.Capacity.SampledAt != v.History[0].At || v.Capacity.Source != "inventory" {
		t.Fatal(v.Blockers)
	}
	stored, err := h.svc.MigrationDetail(h.actor, v.MigrationRef)
	if err != nil || stored.Capacity == nil || stored.Capacity.Blocked || *stored.Capacity.Checks[1].Used != 4097 {
		t.Fatal("snapshot", err)
	}
	// Simulate a pre-upgrade snapshot. Retain the recorded verdict on that
	// revision, but never carry it forward when the operator revisits the job.
	stored.Capacity = &api.DeliveryCapacity{Checks: []api.DeliveryCheck{{Code: "source_files", Used: &n, Limit: 4096, Blocked: true}}, Blocked: true}
	stored.Blockers = append(stored.Blockers, "capacity")
	raw, err := json.Marshal(stored)
	if err != nil {
		t.Fatal(err)
	}
	if err = h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "UPDATE delivery_migrations SET snapshot=? WHERE id=? AND revision=?", raw, stored.ID, stored.Revision)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	c.MigrationRef = stored.MigrationRef
	v = h.migrate(t, h.actor, c)
	if v.Capacity == nil || v.Capacity.Blocked || slices.Contains(v.Blockers, "capacity") {
		t.Fatal("stale capacity blocker", v.Blockers)
	}
	original, err := h.svc.MigrationDetail(h.actor, stored.MigrationRef)
	if err != nil || original.Capacity == nil || !original.Capacity.Blocked || original.Capacity.Checks[0].Limit != 4096 {
		t.Fatal("lost historical report", err)
	}
	n = 4096
	for _, note := range []string{"repository", "delivery"} {
		prior.Facts[4].Note = note
		c.MigrationRef = v.MigrationRef
		v = h.migrate(t, h.actor, c)
		if v.Capacity == nil || v.Capacity.Blocked != (note == "delivery") || slices.Contains(domain.InventoryBlockers(v.Inventory), "build_credential") != v.Capacity.Blocked {
			t.Fatal(note, v.Capacity)
		}
	}
	n = -1
	if _, err = h.svc.Capacity(h.actor, q); !errors.Is(err, access.ErrInvalid) || domain.ValidInventory(prior) {
		t.Fatal("negative estimate", err)
	}
}

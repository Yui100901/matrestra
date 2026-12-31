package host

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	products "github.com/Yui100901/matrestra/internal/modules/products/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func (h *licenseLab) archivePreview(t *testing.T, actor context.Context, before int64, revoked bool, count int) api.LicenseChange {
	t.Helper()
	c := api.LicenseChange{Action: "archive_batch", ProductID: h.productA.ID, RequestID: rand.Text(), Before: before, IncludeRevoked: revoked}
	v, err := h.licensing.Preview(actor, c)
	if err != nil || v.ArchiveBatch == nil || len(v.ArchiveBatch.Entries) != count {
		t.Fatal("unexpected batch preview", count, err)
	}
	c.ArchiveBatch = v.ArchiveBatch
	return c
}

func TestLicenseArchiveBatchEligibility(t *testing.T) {
	h := licenseFixture(t)
	r := h.writeLicense(t, h.issueChange(5))
	h.occupy(t, h.bidder(t, "过期前占位", r.Keys[0]))
	expired := h.license(t, r.IDs[0])
	h.alter(t, h.license(t, r.IDs[1]), "ban", 0)
	revoked := h.alter(t, h.license(t, r.IDs[2]), "revoke", 0)
	h.archivePreview(t, h.seller, revoked.ChangedAt, true, 0)
	h.now = h.now.Add(time.Second)
	h.archivePreview(t, h.seller, h.now.UnixMilli(), true, 1)
	// An active and a never-activated key must both survive.
	h.bidder(t, "仍在使用", r.Keys[3])
	h.now = time.UnixMilli(expired.ExpiresAt + 1)
	h.archivePreview(t, h.seller, expired.ExpiresAt, false, 0)
	c := h.archivePreview(t, h.seller, h.now.UnixMilli(), false, 1)
	entry := c.ArchiveBatch.Entries[0]
	if entry.ID != expired.ID || entry.Bindings != 1 || entry.ReferenceAt != expired.ExpiresAt || entry.State != "expired" {
		t.Fatal("wrong selection or binding count")
	}
	if batch := h.archivePreview(t, h.seller, c.Before, true, 2).ArchiveBatch; batch.Entries[0].ID != revoked.ID || batch.Entries[0].ReferenceAt != revoked.ChangedAt {
		t.Fatal("wrong retention clock")
	}
	cmd := h.command(t, h.seller, c)
	result, err := h.licensing.Apply(h.seller, cmd)
	if err != nil || !slices.Equal(result.IDs, []string{expired.ID}) || len(result.Keys) > 0 {
		t.Fatal("archive", err)
	}
	if v := h.license(t, expired.ID); v.ArchivedAt != c.Before || v.Generation != expired.Generation+1 {
		t.Fatal("archive generation")
	}
	var n int
	if err := h.db.Read().QueryRowContext(t.Context(), `SELECT count(*) FROM license_bindings WHERE license_id=? AND ended_at>0 AND reason='archive'`, expired.ID).Scan(&n); err != nil || n != 1 {
		t.Fatal("binding recall", err)
	}
	h.archivePreview(t, h.seller, c.Before, false, 0)
	for i, state := range []string{"banned", "revoked", "active", "inactive"} {
		if v := h.license(t, r.IDs[i+1]); v.State != state || v.ArchivedAt != 0 {
			t.Fatal("retained state", state)
		}
	}
}

func TestLicenseArchiveBatchFrozenScope(t *testing.T) {
	h := licenseFixture(t)
	r := h.writeLicense(t, h.issueChange(3))
	for _, id := range r.IDs {
		h.alter(t, h.license(t, id), "revoke", 0)
	}
	other := h.product(t, "另一产品")
	h.now = h.now.Add(time.Second)
	person, actor := h.account(t, "archiver")
	grant := h.bind(t, person, h.create(t, "单产品归档", "licenses.read", "licenses.archive"), products.Scope(h.productA.ID))
	c := h.archivePreview(t, actor, h.now.UnixMilli(), true, 3)
	foreign := c
	foreign.ProductID = other.ID
	if _, err := h.licensing.Preview(actor, foreign); !errors.Is(err, access.ErrDenied) {
		t.Fatal("cross product preview", err)
	}
	_, reader, _ := h.operator(t, "readarchive", "licenses.read")
	if _, err := h.licensing.Preview(reader, c); !errors.Is(err, access.ErrDenied) {
		t.Fatal("reader", err)
	}
	for _, mutate := range []func(*api.LicenseChange){
		func(x *api.LicenseChange) { x.Before = 0 }, func(x *api.LicenseChange) { x.Before++ },
		func(x *api.LicenseChange) { x.ProductID = "" }, func(x *api.LicenseChange) { x.ID = r.IDs[0] },
		func(x *api.LicenseChange) { x.ArchiveBatch = nil },
		func(x *api.LicenseChange) { x.ArchiveBatch.Entries = nil },
		func(x *api.LicenseChange) { x.ArchiveBatch.Entries = x.ArchiveBatch.Entries[:1] },
		func(x *api.LicenseChange) { x.ArchiveBatch.Entries[0].Bindings++ },
		func(x *api.LicenseChange) { x.ArchiveBatch.Entries[0].Revision++ },
		func(x *api.LicenseChange) { x.ArchiveBatch.More = true },
		func(x *api.LicenseChange) { x.IncludeRevoked = false },
	} {
		changed := c
		changed.ArchiveBatch = &api.LicenseArchiveBatch{Entries: slices.Clone(c.ArchiveBatch.Entries)}
		mutate(&changed)
		if _, err := h.licensing.Review(actor, api.LicenseReview{Change: changed}); err == nil {
			t.Fatal("unreviewed or changed set")
		}
	}
	cmd := h.command(t, actor, c)
	h.alter(t, h.license(t, c.ArchiveBatch.Entries[2].ID), "restore", 0)
	if _, err := h.licensing.Apply(actor, cmd); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale archive set", err)
	}
	c = h.archivePreview(t, actor, c.Before, true, 2)
	cmd = h.command(t, actor, c)
	if err := h.s.Withdraw(h.admin, withdraw(grant)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.licensing.Apply(actor, cmd); !errors.Is(err, access.ErrDenied) {
		t.Fatal("revoked approval", err)
	}
	for _, id := range r.IDs {
		if h.license(t, id).ArchivedAt != 0 {
			t.Fatal("unexpected archive")
		}
	}
}

func TestLicenseArchiveBatchAtomicPaging(t *testing.T) {
	h := licenseFixture(t)
	r := h.writeLicense(t, h.issueChange(21))
	for _, id := range r.IDs {
		h.alter(t, h.license(t, id), "revoke", 0)
	}
	h.now = h.now.Add(time.Second)
	before := h.now.UnixMilli()
	c := h.archivePreview(t, h.seller, before, true, 20)
	if !c.ArchiveBatch.More {
		t.Fatal("page boundary")
	}
	cmd := h.command(t, h.seller, c)
	exec := func(query string) {
		t.Helper()
		if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error { _, err := tx.ExecContext(ctx, query); return err }); err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE TRIGGER interrupt_archive BEFORE INSERT ON audit_records WHEN NEW.action='licenses.archive'
 AND (SELECT count(*) FROM license_registry WHERE archived_at>0)=2 BEGIN SELECT RAISE(ABORT,'injected'); END;`)
	if out, err := h.licensing.Apply(h.seller, cmd); err == nil || len(out.IDs) > 0 {
		t.Fatal("partial success")
	}
	var count int
	if err := h.db.Read().QueryRowContext(t.Context(), `SELECT count(*) FROM license_registry WHERE archived_at>0`).Scan(&count); err != nil || count != 0 {
		t.Fatal("rollback", err)
	}
	exec(`DROP TRIGGER interrupt_archive`)
	out, err := h.licensing.Apply(h.seller, cmd)
	if err != nil || out.Repeated || len(out.IDs) != 20 {
		t.Fatal("retry", err)
	}
	replay, err := h.licensing.Apply(h.seller, cmd)
	if err != nil || !replay.Repeated || !slices.Equal(replay.IDs, out.IDs) {
		t.Fatal("receipt", err)
	}
	cmd.Change.Before--
	if _, err := h.licensing.Apply(h.seller, cmd); !errors.Is(err, access.ErrConflict) {
		t.Fatal("changed request", err)
	}
	c = h.archivePreview(t, h.seller, before, true, 1)
	if c.ArchiveBatch.More || slices.Contains(out.IDs, c.ArchiveBatch.Entries[0].ID) {
		t.Fatal("wrong second page")
	}
	h.writeLicense(t, c)
	if err := h.db.Read().QueryRowContext(t.Context(), `SELECT count(*) FROM license_events WHERE action='licenses.archive'`).Scan(&count); err != nil || count != 21 {
		t.Fatal("per-license events", err)
	}
	if err := h.db.Read().QueryRowContext(t.Context(), `SELECT count(*) FROM audit_records WHERE action='licenses.archive'`).Scan(&count); err != nil || count != 21 {
		t.Fatal("per-license audit", err)
	}
	v := h.alter(t, h.license(t, out.IDs[0]), "unarchive", 0)
	if v.State != "revoked" || v.ArchivedAt != 0 {
		t.Fatal("unarchive must not restore access")
	}
}

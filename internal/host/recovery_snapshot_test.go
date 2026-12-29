package host

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/internal/modules/iam/app"
	"github.com/Yui100901/matrestra/internal/modules/notes"
	"github.com/Yui100901/matrestra/internal/platform/lifecycle"
	"github.com/Yui100901/matrestra/internal/platform/module"
	"github.com/Yui100901/matrestra/internal/platform/store"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func recoverySchemas(t *testing.T, bundles []module.Bundle) []store.Schema {
	t.Helper()
	var schemas []store.Schema
	for _, b := range bundles {
		d, err := module.Parse(b.Manifest)
		if err != nil {
			t.Fatal(err)
		}
		schemas = append(schemas, store.Schema{Definition: d, Files: b.Migrations, Snapshot: b.Snapshot})
	}
	return schemas
}

// Keep the original timeline available until the test has created a real
// post-snapshot change. Only the isolated sibling runs the resume hooks.
func recoverySnapshot(t *testing.T, h *lab) func() *lab {
	t.Helper()
	ctx := t.Context()
	root := t.TempDir()
	src := filepath.Join(root, "snapshot")
	schemas := recoverySchemas(t, h.bundles)
	started := time.Now()
	if err := h.db.Backup(ctx, src, h.key, schemas, store.Settings{Listen: "127.0.0.1:7331"}); err != nil {
		t.Fatal(err)
	}
	if err := store.Verify(ctx, src, h.key, schemas); err != nil {
		t.Fatal(err)
	}
	t.Logf("backup and verify %s, modules %d", time.Since(started), len(schemas))
	return func() *lab {
		t.Helper()
		if err := h.db.Close(); err != nil {
			t.Fatal(err)
		}
		dest := filepath.Join(root, "isolated")
		started := time.Now()
		if err := store.Restore(ctx, src, dest, h.key, schemas); err != nil {
			t.Fatal(err)
		}
		restored := &lab{key: h.key, bundles: h.bundles, now: h.now}
		restored.reopen = func() {
			t.Helper()
			if restored.db != nil {
				if err := restored.db.Close(); err != nil {
					t.Fatal(err)
				}
			}
			db, err := store.Open(ctx, dest, restored.key)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { db.Close() })
			restored.db = db
			restored.bus = work.New(db)
			restored.bus.Now = func() time.Time { return restored.now }
			restored.bus.BeforeResume = expireRestored(restored.bundles)
		}
		restored.reopen()
		if frozen, err := restored.db.Frozen(ctx); err != nil || !frozen {
			t.Fatal("restore not isolated", err)
		}
		t.Logf("restore and open isolated %s", time.Since(started))
		return restored
	}
}

func resumeRecovered(t *testing.T, h *lab) {
	t.Helper()
	ctx := t.Context()
	report, err := h.bus.Report(ctx)
	if err != nil || !report.Frozen || len(report.Pending) != 0 {
		t.Fatal("unexpected pending work", len(report.Pending), err)
	}
	if err := h.bus.Resume(ctx, report.Instance); err != nil {
		t.Fatal("resume", err)
	}
	if frozen, err := h.db.Frozen(ctx); err != nil || frozen {
		t.Fatal("still isolated", err)
	}
}

func attachRecovered(t *testing.T, h *roleLab, r *lab) {
	t.Helper()
	h.lab = r
	h.s = newAccounts(t, r)
	manager, err := lifecycle.New(t.Context(), r.bus, r.bundles, h.s.Authorize)
	if err != nil {
		t.Fatal(err)
	}
	manager.CanSummarize = h.s.CanSummarize
	h.Manager = manager
}

func recoveryDDL(t *testing.T, r *lab, query string) {
	t.Helper()
	if err := r.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, query)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestRecoverySnapshotOutstandingRequest(t *testing.T) {
	ctx := t.Context()
	h := newLab(t, notes.Bundle)
	h.change(t, "notes", true)
	id, err := h.Start(ctx, "notes")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.bus.Reconcile(ctx, work.Pending{Kind: "request", ID: id}, false); !errors.Is(err, work.ErrReview) {
		t.Fatal("abandoned a live request", err)
	}
	restore := recoverySnapshot(t, h)
	if err := h.Receipt(ctx, "notes", id); err != nil {
		t.Fatal(err)
	}
	r := restore()
	report, err := r.bus.Report(ctx)
	if err != nil || len(report.Pending) != 1 || report.Pending[0].Kind != "request" || report.Pending[0].ID != id {
		t.Fatal("missing request from snapshot", err)
	}
	if err := r.bus.Resume(ctx, report.Instance); !errors.Is(err, work.ErrReview) {
		t.Fatal("resumed with an outstanding request", err)
	}
	item := report.Pending[0]
	if err := r.bus.Reconcile(ctx, item, true); !errors.Is(err, work.ErrReview) {
		t.Fatal("synthesized receipt", err)
	}
	if err := r.bus.Reconcile(ctx, item, false); err != nil {
		t.Fatal("abandon during isolation", err)
	}
	if err := r.bus.Reconcile(ctx, item, false); !errors.Is(err, work.ErrReview) {
		t.Fatal("duplicate abandonment", err)
	}
	resumeRecovered(t, r)
	var n int
	if err := r.db.Read().QueryRowContext(ctx, "SELECT count(*) FROM audit_records WHERE target=? AND action='reconcile.request' AND outcome='failed'", id).Scan(&n); err != nil || n != 1 {
		t.Fatal("missing abandonment audit", err)
	}
}

func TestRecoverySnapshotConsumedApproval(t *testing.T) {
	h := reviewFixture(t)
	consumed, err := h.s.ExecuteReview(h.applicant, h.approved(t).ReviewRef)
	if err != nil {
		t.Fatal(err)
	}
	pending, approved := h.pending(t), h.approved(t)
	restore := recoverySnapshot(t, h.lab)
	if _, err := h.s.ExecuteReview(h.applicant, approved.ReviewRef); err != nil {
		t.Fatal(err)
	}
	h.effectCount(t, "notes.release", 2)
	r := restore()
	ctx := t.Context()
	// Fail the last write. Expiration, unfreeze and audit must commit together.
	recoveryDDL(t, r, `CREATE TRIGGER fail_resume BEFORE INSERT ON audit_records WHEN NEW.action='reconcile.resume'
 BEGIN SELECT RAISE(ABORT,'resume interrupted'); END`)
	report, err := r.bus.Report(ctx)
	if err != nil || r.bus.Resume(ctx, report.Instance) == nil {
		t.Fatal("expected resume rollback", err)
	}
	var n int
	if err := r.db.Read().QueryRowContext(ctx, "SELECT count(*) FROM sample_reviews WHERE expires_at=0").Scan(&n); err != nil || n != 0 {
		t.Fatal("partial expiration", err)
	}
	recoveryDDL(t, r, "DROP TRIGGER fail_resume")
	resumeRecovered(t, r)
	if err := r.db.Read().QueryRowContext(ctx, "SELECT count(*) FROM sample_reviews WHERE id=? AND state='consumed' AND revision=? AND expires_at=?", consumed.ID, consumed.Revision, consumed.ExpiresAt).Scan(&n); err != nil || n != 1 {
		t.Fatal("lost consumed decision", err)
	}
	attachRecovered(t, h.roleLab, r)
	s := h.s
	if _, err := s.Me(h.applicant); !errors.Is(err, app.ErrSession) {
		t.Fatal("restored session", err)
	}
	applicant := mustLogin(t, s, "east", h.alice.Handle, operatorProof().Password)
	reviewer := mustLogin(t, s, "east", h.bob.Handle, operatorProof().Password)
	if _, err := s.ExecuteReview(applicant, approved.ReviewRef); !errors.Is(err, app.ErrDenied) {
		t.Error("approval from old snapshot executable again", err)
	}
	if _, err := s.ApproveReview(reviewer, pending.ReviewRef); !errors.Is(err, app.ErrDenied) {
		t.Error("old pending review became actionable", err)
	}
	approved.Revision++
	if _, err := s.ExecuteReview(applicant, approved.ReviewRef); !errors.Is(err, app.ErrDenied) {
		t.Error("expired approval executable with updated revision", err)
	}
	h.applicant, h.reviewer = applicant, reviewer
	h.effectCount(t, "notes.release", 1)
	if _, err := s.ExecuteReview(applicant, h.approved(t).ReviewRef); err != nil {
		t.Fatal("fresh approval", err)
	}
	h.effectCount(t, "notes.release", 2)
}

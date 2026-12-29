package notes

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/internal/platform/module"
)

var reviews = module.Reviews{
	RequiresLicense: true,
	Request:         "notes.request", Approve: "notes.approve", Execute: "notes.release",
	Create: createReview, Load: loadReview, Advance: advanceReview,
}

// A decision may already have been consumed on the original timeline.
// Keep its history but require a fresh request after restoring a backup.
func expireReviews(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, `UPDATE sample_reviews SET expires_at=0,revision=revision+1
 WHERE state IN ('pending','approved') AND expires_at>0`)
	return err
}

func createReview(ctx context.Context, tx *sql.Tx, d module.Decision) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO sample_reviews
 (space_id,id,revision,target_id,target_revision,project,environment,node,object_id,requester,approver,state,expires_at)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`, d.Space, d.ID, d.Revision, d.TargetID, d.TargetRevision, d.Scope.Project, d.Scope.Environment, d.Scope.Node, d.Scope.Object, d.Requester, d.Approver, d.State, d.ExpiresAt)
	return err
}
func loadReview(ctx context.Context, tx *sql.Tx, space, id string) (module.Decision, error) {
	var d module.Decision
	d.Module = "notes"
	err := tx.QueryRowContext(ctx, `SELECT space_id,id,revision,target_id,target_revision,project,environment,node,object_id,
 requester,approver,state,expires_at FROM sample_reviews WHERE space_id=? AND id=?`, space, id).Scan(
		&d.Space, &d.ID, &d.Revision, &d.TargetID, &d.TargetRevision, &d.Scope.Project, &d.Scope.Environment, &d.Scope.Node, &d.Scope.Object,
		&d.Requester, &d.Approver, &d.State, &d.ExpiresAt)
	return d, err
}
func advanceReview(ctx context.Context, tx *sql.Tx, d module.Decision) error {
	prev := "pending"
	if d.State == "consumed" {
		prev = "approved"
	} else if d.State != "approved" {
		return sql.ErrNoRows
	}
	res, err := tx.ExecContext(ctx, `UPDATE sample_reviews SET state=?,approver=?,revision=revision+1
 WHERE space_id=? AND id=? AND state=? AND revision=? AND expires_at=?`, d.State, d.Approver, d.Space, d.ID, prev, d.Revision-1, d.ExpiresAt)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return sql.ErrNoRows
	}
	return nil
}

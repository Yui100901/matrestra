package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Direct HTTP probes can leave the process without a stored credential.
// Keep their history and destinations but require an explicit policy review
// before scheduling any more traffic on a historical installation.
func BeforeResume(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `SELECT space_id,id FROM service_records
 WHERE next_at>0 OR boundary>0 OR job!=''`)
	if err != nil {
		return err
	}
	defer rows.Close()
	type ref struct{ space, id string }
	var pending []ref
	for rows.Next() {
		var v ref
		if err := rows.Scan(&v.space, &v.id); err != nil {
			return err
		}
		pending = append(pending, v)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, v := range pending {
		r, err := get(ctx, tx, v.space, v.id)
		if err != nil {
			return err
		}
		prev := r.policy.Revision
		r.policy.Enabled = false
		r.policy.Revision++
		raw, err := json.Marshal(r.policy)
		if err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `UPDATE service_records SET policy=?,revision=?,generation=generation+1,
 job='',next_at=0,boundary=0 WHERE space_id=? AND id=? AND revision=?`, raw, r.policy.Revision, v.space, v.id, prev)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return access.ErrConflict
		}
	}
	return nil
}

// ResumeSpace skips missed probes and maintenance boundaries. A subsequent
// interval still calls begin and validates the policy owner's current grants.
func ResumeSpace(ctx context.Context, tx *sql.Tx, space string, now int64) error {
	rows, err := tx.QueryContext(ctx, "SELECT id FROM service_records WHERE space_id=?", space)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		r, err := get(ctx, tx, space, id)
		if err != nil {
			return err
		}
		next := int64(0)
		if r.policy.Enabled {
			next = time.UnixMilli(now).Add(time.Duration(r.policy.IntervalSeconds) * time.Second).UnixMilli()
		}
		if _, err := tx.ExecContext(ctx, `UPDATE service_records SET generation=generation+1,job='',boundary=?,
 next_at=CASE WHEN next_at BETWEEN 1 AND ? OR job!='' THEN ? ELSE next_at END WHERE space_id=? AND id=?`,
			boundary(r.policy, now), now, next, space, id); err != nil {
			return err
		}
	}
	return nil
}

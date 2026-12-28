package app

import (
	"context"
	"database/sql"
	"time"
)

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

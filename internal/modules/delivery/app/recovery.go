package app

import (
	"context"
	"database/sql"
	"encoding/json"
)

// Reconnecting a storage host or a credential must not re-enable an old
// retention policy. Keep jobs and copies for independent reconciliation.
func pauseRestoredSchedules(ctx context.Context, tx *sql.Tx, now int64) error {
	if _, err := tx.ExecContext(ctx, `UPDATE delivery_protection SET next_at=0,cleanup_at=0,stale=1
 WHERE next_at>0 OR cleanup_at>0`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE delivery_protection_jobs SET status='review',reason='interrupted',finished_at=?
 WHERE status IN ('queued','running')`, now); err != nil {
		return err
	}
	// The management API reads the embedded config. Pause it together with the
	// polling deadline, leaving the last observed commit and receipt log intact.
	ids, err := spaceIDs(tx.QueryContext(ctx, "SELECT id FROM delivery_hooks"))
	if err != nil {
		return err
	}
	for _, id := range ids {
		h, err := loadHook(ctx, tx, id)
		if err != nil {
			return err
		}
		if !h.Config.Enabled {
			continue
		}
		h.Config.Enabled = false
		h.Config.Revision++
		h.Last = ""
		data, err := json.Marshal(h)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE delivery_hooks SET snapshot=?,revision=?,next_at=0 WHERE id=?`, data, h.Config.Revision, id); err != nil {
			return err
		}
	}
	return nil
}

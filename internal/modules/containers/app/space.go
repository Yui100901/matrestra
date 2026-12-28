package app

import (
	"context"
	"database/sql"
)

// DrainSpace removes unaccepted previews and releases only reservations which
// have never reached the engine. Unknown results keep their physical lock.
func DrainSpace(ctx context.Context, tx *sql.Tx, space string, now int64) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM containers_operations WHERE space_id=? AND state='preview'", space); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, "SELECT id FROM containers_operations WHERE space_id=? AND state IN ('queued','running','inspecting')", space)
	if err != nil {
		return err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		o, err := load(ctx, tx, space, id)
		if err != nil {
			return err
		}
		if o.State == "queued" {
			if err := release(ctx, tx, o); err != nil {
				return err
			}
			o.State, o.FinishedAt = "failed", now
		} else {
			if err := owns(ctx, tx, o); err != nil {
				return err
			}
			o.State = "review"
		}
		o.Outcome = "space_paused"
		if err = storeOperation(ctx, tx, o.Binding.Actor, &o); err != nil {
			return err
		}
	}
	return nil
}

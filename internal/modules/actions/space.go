package actions

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

var spaceHooks = module.SpaceHooks{
	Inspect: func(ctx context.Context, tx *sql.Tx, space string, now int64) (api.SpaceWork, error) {
		var v api.SpaceWork
		err := tx.QueryRowContext(ctx, `SELECT
 (SELECT count(*) FROM action_targets WHERE space_id=?1 AND state IN ('queued','sent','received')),
 (SELECT count(*) FROM action_targets WHERE space_id=?1 AND state='unknown' AND checked_at=0)`, space).Scan(&v.Running, &v.Review)
		return v, err
	},
	Pause: func(ctx context.Context, tx *sql.Tx, space string, now int64) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM action_previews WHERE space_id=?", space); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM action_dispatch WHERE space_id=?", space); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "UPDATE action_targets SET state='cancelled',reason='disabled',finished_at=? WHERE space_id=? AND state='queued'", now, space)
		return err
	}, Resume: func(ctx context.Context, tx *sql.Tx, space string, now int64) error {
		// A cancelled drain invalidates the old device sessions as well. Sent
		// commands without a final receipt now require explicit reconciliation.
		_, err := tx.ExecContext(ctx, "UPDATE action_targets SET state='unknown',reason='restored',finished_at=? WHERE space_id=? AND state IN ('sent','received')", now, space)
		return err
	},
}

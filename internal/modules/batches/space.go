package batches

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

var spaceHooks = module.SpaceHooks{
	Inspect: func(ctx context.Context, tx *sql.Tx, space string, now int64) (api.SpaceWork, error) {
		var v api.SpaceWork
		err := tx.QueryRowContext(ctx, "SELECT count(*) FROM batch_runs WHERE space_id=? AND state!='finished'", space).Scan(&v.Running)
		return v, err
	},
	Pause: func(ctx context.Context, tx *sql.Tx, space string, _ int64) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM batch_previews WHERE space_id=?", space); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "UPDATE batch_runs SET state='stopping',due_at=0 WHERE space_id=? AND state IN ('running','draining','paused')", space)
		return err
	},
}

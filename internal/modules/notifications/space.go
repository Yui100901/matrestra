package notifications

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

var spaceHooks = module.SpaceHooks{
	Inspect: func(ctx context.Context, tx *sql.Tx, space string, now int64) (api.SpaceWork, error) {
		var v api.SpaceWork
		err := tx.QueryRowContext(ctx, `SELECT count(*) FROM notification_mail WHERE space_id=? AND state IN ('queued','sending')`, space).Scan(&v.Running)
		return v, err
	},
	Pause: func(ctx context.Context, tx *sql.Tx, space string, now int64) error {
		_, err := tx.ExecContext(ctx, "UPDATE notification_mail SET state='cancelled',updated_at=?,reason='suspended',next_at=0 WHERE space_id=? AND state='queued'", now, space)
		return err
	},
}

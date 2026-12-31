package ops

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ops/app"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

var spaceHooks = module.SpaceHooks{
	Inspect: func(ctx context.Context, tx *sql.Tx, space string, now int64) (api.SpaceWork, error) {
		var v api.SpaceWork
		err := tx.QueryRowContext(ctx, `SELECT
 (SELECT count(*) FROM ops_runs WHERE space_id=?1 AND status IN ('running','paused')) +
 (SELECT count(*) FROM ops_diagnostics WHERE space_id=?1 AND status IN ('queued','offered','running') AND deadline>?2),
 (SELECT count(*) FROM ops_runs WHERE space_id=?1 AND status='review') +
 (SELECT count(*) FROM ops_diagnostics WHERE space_id=?1 AND (status='unknown' OR (status='running' AND deadline<=?2))),
 (SELECT count(*) FROM ops_plans WHERE space_id=?1 AND next_at>0)`, space, now).Scan(&v.Running, &v.Review, &v.Plans)
		return v, err
	},
	Pause: app.DrainSpace, Resume: app.ResumeSpace,
}

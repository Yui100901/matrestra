package engine

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/app"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

var spaceHooks = module.SpaceHooks{
	Inspect: func(ctx context.Context, tx *sql.Tx, space string, now int64) (api.SpaceWork, error) {
		var v api.SpaceWork
		err := tx.QueryRowContext(ctx, `SELECT
 (SELECT count(*) FROM engine_runs WHERE space_id=?1 AND status='running'),
 (SELECT count(*) FROM engine_runs WHERE space_id=?1 AND status='review'),
 (SELECT count(*) FROM engine_rules WHERE space_id=?1 AND source='CRON' AND enabled=1)`, space).Scan(&v.Running, &v.Review, &v.Plans)
		return v, err
	},
	Pause: app.DrainSpace, Resume: app.ResumeSpace,
}

package containers

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/app"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

var spaceHooks = module.SpaceHooks{
	Inspect: func(ctx context.Context, tx *sql.Tx, space string, now int64) (api.SpaceWork, error) {
		var v api.SpaceWork
		err := tx.QueryRowContext(ctx, `SELECT
 (SELECT count(*) FROM containers_operations WHERE space_id=?1 AND state IN ('queued','running','inspecting')),
 (SELECT count(*) FROM containers_operations WHERE space_id=?1 AND state='review')`, space).Scan(&v.Running, &v.Review)
		return v, err
	},
	Pause: app.DrainSpace,
}

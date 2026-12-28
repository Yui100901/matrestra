package delivery

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/app"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

var spaceHooks = module.SpaceHooks{
	Inspect: func(ctx context.Context, tx *sql.Tx, space string, now int64) (api.SpaceWork, error) {
		var v api.SpaceWork
		err := tx.QueryRowContext(ctx, `SELECT
 (SELECT count(*) FROM delivery_hooks WHERE space_id=?1 AND next_at>0)+
 (SELECT count(*) FROM delivery_protection WHERE space_id=?1 AND (next_at>0 OR cleanup_at>0))+
 (SELECT count(*) FROM delivery_external_jobs WHERE space_id=?1 AND enabled=1 AND retired=0),
 (SELECT count(*) FROM delivery_deployments WHERE space_id=?1 AND status='running')+
 (SELECT count(*) FROM delivery_protection_jobs WHERE space_id=?1 AND status IN ('queued','running')),
 (SELECT count(*) FROM delivery_deployments WHERE space_id=?1 AND status='review')`, space).Scan(&v.Plans, &v.Running, &v.Review)
		return v, err
	},
	Pause: app.DrainSpace, Resume: app.ResumeSpace,
}

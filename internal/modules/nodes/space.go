package nodes

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

var spaceHooks = module.SpaceHooks{
	Inspect: func(ctx context.Context, tx *sql.Tx, space string, now int64) (api.SpaceWork, error) {
		var v api.SpaceWork
		err := tx.QueryRowContext(ctx, `SELECT count(*) FROM node_snapshots s JOIN node_groups g
 ON g.space_id=s.space_id AND g.id=s.group_id AND g.revision=s.revision
 WHERE s.space_id=? AND g.retired=0 AND s.reviewer IS NULL AND s.cancelled_at IS NULL
 AND json_array_length(CAST(s.frozen AS TEXT),'$.highRisk')>0`, space).Scan(&v.Approvals)
		return v, err
	},
	Pause: func(ctx context.Context, tx *sql.Tx, space string, now int64) error {
		_, err := tx.ExecContext(ctx, `UPDATE node_snapshots SET cancelled_at=?
 WHERE space_id=? AND reviewer IS NULL AND cancelled_at IS NULL AND json_array_length(CAST(frozen AS TEXT),'$.highRisk')>0`, now, space)
		return err
	},
}

package ai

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
 (SELECT count(*) FROM ai_controls WHERE space_id=?1 AND state IN ('pending','approved') AND expires_at>?2)+
 (SELECT count(*) FROM ai_proposals WHERE space_id=?1 AND state IN ('pending','approved') AND expires_at>?2),
 (SELECT count(*) FROM ai_turns WHERE space_id=?1 AND state='running'),
 (SELECT count(*) FROM ai_proposals WHERE space_id=?1 AND state IN ('claimed','unknown'))`, space, now).Scan(&v.Approvals, &v.Running, &v.Review)
		return v, err
	},
	Pause: func(ctx context.Context, tx *sql.Tx, space string, now int64) error {
		if _, err := tx.ExecContext(ctx, `UPDATE ai_controls SET state='revoked',revision=revision+1,updated_at=?
 WHERE space_id=? AND state IN ('pending','approved')`, now, space); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE ai_proposals SET state='revoked',revision=revision+1
 WHERE space_id=? AND state IN ('pending','approved')`, space); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE ai_turns SET state='interrupted' WHERE space_id=? AND state='running'", space); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "UPDATE ai_sessions SET lease='',deadline=0 WHERE space_id=? AND lease<>''", space)
		return err
	},
}

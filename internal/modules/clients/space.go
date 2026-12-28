package clients

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

var spaceHooks = module.SpaceHooks{
	Inspect: func(ctx context.Context, tx *sql.Tx, space string, now int64) (api.SpaceWork, error) {
		var v api.SpaceWork
		err := tx.QueryRowContext(ctx, "SELECT count(*) FROM client_consents WHERE space_id=? AND expires_at>?", space, now).Scan(&v.Approvals)
		return v, err
	},
	Pause: func(ctx context.Context, tx *sql.Tx, space string, now int64) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM client_bookmarks WHERE grant_id IN (SELECT id FROM client_grants WHERE space_id=?)", space); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM client_consents WHERE space_id=?", space); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM client_sessions WHERE space_id=?", space)
		return err
	},
}

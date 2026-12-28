package identity

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

var spaceHooks = module.SpaceHooks{
	Inspect: func(ctx context.Context, tx *sql.Tx, space string, now int64) (api.SpaceWork, error) {
		var v api.SpaceWork
		err := tx.QueryRowContext(ctx, `SELECT count(*) FROM device_sessions s JOIN device_identities d ON d.id=s.device_id
 WHERE d.space_id=? AND s.ended_at IS NULL AND s.detached_at=0 AND s.idle_until>?`, space, now).Scan(&v.Devices)
		return v, err
	},
	Pause: func(ctx context.Context, tx *sql.Tx, space string, _ int64) error {
		_, err := tx.ExecContext(ctx, "DELETE FROM device_challenges WHERE device_id IN (SELECT id FROM device_identities WHERE space_id=?)", space)
		return err
	}, Resume: func(ctx context.Context, tx *sql.Tx, space string, now int64) error {
		// Ending quarantine never revives an authenticated transport.
		if _, err := tx.ExecContext(ctx, `UPDATE device_identities SET generation=generation+1,revision=revision+1,changed_at=?,reason='space.resume'
 WHERE space_id=? AND EXISTS (SELECT 1 FROM device_sessions s WHERE s.device_id=device_identities.id AND s.ended_at IS NULL)`, now, space); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE device_sessions SET ended_at=?,reason='space.resume'
 WHERE ended_at IS NULL AND device_id IN (SELECT id FROM device_identities WHERE space_id=?)`, now, space)
		return err
	},
}

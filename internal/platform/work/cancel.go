package work

import (
	"context"
	"database/sql"
)

// CancelQueued releases queue capacity for a superseded local task. A leased
// command still owns its receipt and must check the durable business version
// in Finish. Both paths serialize with the caller's cancellation transaction.
func (b *Bus) CancelQueued(ctx context.Context, tx *sql.Tx, t Trace, route Route, id string) error {
	if !valid(route.Module, route.Name, id) {
		return ErrInvalid
	}
	result, err := tx.ExecContext(ctx, `UPDATE jobs SET state='done'
 WHERE id=? AND module=? AND kind=? AND space_id=? AND target=? AND state='queued' AND recovery='retry'`,
		id, route.Module, route.Name, t.Space, t.Target)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil || n == 0 {
		return err
	}
	return b.Audit(ctx, tx, t, "job.cancel", "ok")
}

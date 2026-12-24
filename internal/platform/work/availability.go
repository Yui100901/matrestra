package work

import (
	"context"
	"database/sql"
)

// Generation changes across disable/enable cycles. An old stream must not
// acquire fresh permissions just because its provider has been reinstalled.
func (b *Bus) Generation(ctx context.Context, tx *sql.Tx, id string) (int64, error) {
	if err := b.Require(ctx, tx, id); err != nil {
		return 0, err
	}
	var rev int64
	err := tx.QueryRowContext(ctx, "SELECT revision FROM module_states WHERE module=? AND state='enabled'", id).Scan(&rev)
	return rev, err
}

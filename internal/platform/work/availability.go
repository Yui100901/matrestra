package work

import (
	"context"
	"database/sql"
)

// ModuleRevision is a change marker for live sessions, not an authorization
// check. Every transition increments one row, including drain completion.
// Summing rather than taking the maximum also detects changes to older rows.
func (b *Bus) ModuleRevision(ctx context.Context) (int64, error) {
	var rev int64
	err := b.DB.Read().QueryRowContext(ctx, "SELECT coalesce(sum(revision),0) FROM module_states").Scan(&rev)
	return rev, err
}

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

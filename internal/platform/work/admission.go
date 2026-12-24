package work

import (
	"context"
	"database/sql"
)

// Admit checks the holder and generation before persisting an operation
// intent. Unlike Finish it leaves the lease live for an external call.
// Both checks are required: a lease can expire during the call.
func (b *Bus) Admit(ctx context.Context, lease Job, prepare Command) error {
	return b.withLease(ctx, lease, func(ctx context.Context, tx *sql.Tx, j Job) error {
		if j.Module != lease.Module || j.Kind != lease.Kind || j.Space != lease.Space || j.Target != lease.Target || j.Subject != lease.Subject || j.Actor != lease.Actor || j.Cause != lease.Cause {
			return ErrLease
		}
		if err := b.Require(ctx, tx, j.Module); err != nil {
			return err
		}
		if err := prepare(ctx, tx); err != nil {
			return err
		}
		var deadline int64
		if err := tx.QueryRowContext(ctx, "SELECT lease_until FROM jobs WHERE id=?", j.ID).Scan(&deadline); err != nil {
			return err
		}
		if deadline <= b.Now().UnixMilli() {
			return ErrLease
		}
		return nil
	})
}

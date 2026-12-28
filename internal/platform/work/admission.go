package work

import (
	"context"
	"database/sql"
)

// RecordResult checkpoints one completed attempt without renewing the lease
// or admitting further work. The same immutable trace and deadline checks as
// Finish apply even when a stop occurred while the remote call was running.
func (b *Bus) RecordResult(ctx context.Context, lease Job, apply func(context.Context, *sql.Tx, bool) error) error {
	return b.withLease(ctx, lease, func(ctx context.Context, tx *sql.Tx, current Job) error {
		if !current.stopped {
			if err := b.Require(ctx, tx, current.Module); err != nil {
				return err
			}
		}
		if err := apply(ctx, tx, current.stopped); err != nil {
			return err
		}
		_, err := b.ReceiptOnly(ctx, tx, current)
		return err
	})
}

// Admit checks the holder and generation before persisting an operation
// intent. Unlike Finish it leaves the lease live for an external call.
// Both checks are required: a lease can expire during the call.
func (b *Bus) Admit(ctx context.Context, lease Job, prepare Command) error {
	return b.withLease(ctx, lease, func(ctx context.Context, tx *sql.Tx, j Job) error {
		if j.stopped {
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

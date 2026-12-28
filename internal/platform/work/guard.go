package work

import (
	"context"
	"database/sql"
	"errors"
)

// CheckLease fences the final authorization check made inside an adapter's
// writer transaction, including the time spent establishing a connection.
func (b *Bus) CheckLease(ctx context.Context, tx *sql.Tx, j Job) error {
	if err := b.running(ctx, tx); err != nil {
		return err
	}
	if err := b.Require(ctx, tx, j.Module); err != nil {
		return err
	}
	stopped, err := b.ReceiptOnly(ctx, tx, j)
	if stopped {
		return ErrLease
	}
	return err
}

// ReceiptOnly checks the original lease generation inside a result callback.
// Its result is never authority to issue another command.
func (b *Bus) ReceiptOnly(ctx context.Context, tx *sql.Tx, j Job) (bool, error) {
	current, err := readJob(tx.QueryRowContext(ctx, "SELECT "+jobFields+" FROM jobs WHERE id=? AND state='leased' AND holder=? AND generation=? AND lease_until>?", j.ID, j.Holder, j.Generation, b.Now().UnixMilli()))
	if errors.Is(err, sql.ErrNoRows) || err == nil && (j.Trace != current.Trace || j.Spec != current.Spec) {
		return false, ErrLease
	}
	return current.stopped, err
}

// ActiveJob prevents manual reconciliation from racing a queued or leased
// coordinator. The owning module checks resource access separately.
func (b *Bus) ActiveJob(ctx context.Context, tx *sql.Tx, space, id string) (bool, error) {
	var active bool
	err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM jobs WHERE space_id=? AND id=? AND state IN ('queued','leased'))", space, id).Scan(&active)
	return active, err
}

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
	var ok int
	err := tx.QueryRowContext(ctx, "SELECT 1 FROM jobs WHERE id=? AND state='leased' AND holder=? AND generation=? AND lease_until>?", j.ID, j.Holder, j.Generation, b.Now().UnixMilli()).Scan(&ok)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrLease
	}
	return err
}

// ActiveJob prevents manual reconciliation from racing a queued or leased
// coordinator. The owning module checks resource access separately.
func (b *Bus) ActiveJob(ctx context.Context, tx *sql.Tx, space, id string) (bool, error) {
	var active bool
	err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM jobs WHERE space_id=? AND id=? AND state IN ('queued','leased'))", space, id).Scan(&active)
	return active, err
}

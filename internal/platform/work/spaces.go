package work

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/store"
)

const (
	SpaceActive   = "active"
	SpaceDraining = "draining"
	SpaceArchived = "archived"
)

// ErrSpaceStopped preserves the same non-dispatch semantics as a module
// stop while distinguishing a deliberate space change for interactive users.
var ErrSpaceStopped = fmt.Errorf("space stopped: %w", ErrUnavailable)

// StoppedSpaces is internal to the administrator safety check. Do not expose
// these IDs to callers with a grant to only one space.
func (b *Bus) StoppedSpaces(ctx context.Context, tx *sql.Tx) (map[string]bool, error) {
	rows, err := tx.QueryContext(ctx, "SELECT space_id FROM platform_space_states WHERE state!='active'")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	spaces := map[string]bool{}
	for rows.Next() {
		var space string
		if err := rows.Scan(&space); err != nil {
			return nil, err
		}
		spaces[space] = true
	}
	return spaces, rows.Err()
}

// ScheduleExclusions returns a bound value for cross-space clock scans.
// Space IDs are server-generated identifiers and cannot contain '|'. Owners
// apply instr(?, '|' || space_id || '|')=0 before ORDER BY and LIMIT so a
// stopped tenant cannot exhaust the batch or suppress an active neighbour.
// This is a scheduling filter, never a substitute for an authorization check.
func (b *Bus) ScheduleExclusions(ctx context.Context, tx *sql.Tx) (string, error) {
	var exclude string
	err := tx.QueryRowContext(ctx, "SELECT coalesce('|'||group_concat(space_id,'|')||'|','') FROM platform_space_states WHERE state!='active'").Scan(&exclude)
	return exclude, err
}

// SpaceState is read inside the same transaction as the operation it fences.
// Existing installations and the instance clock have no state row.
func (b *Bus) SpaceState(ctx context.Context, tx *sql.Tx, space string) (string, int64, error) {
	var state string
	var at int64
	err := store.Repeated(tx).QueryRowContext(ctx, "SELECT state,changed_at FROM platform_space_states WHERE space_id=?", space).Scan(&state, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return SpaceActive, 0, nil
	}
	return state, at, err
}

func (b *Bus) RequireSpace(ctx context.Context, tx *sql.Tx, space string) error {
	state, _, err := b.SpaceState(ctx, tx, space)
	if err != nil {
		return err
	}
	if state != SpaceActive {
		return ErrSpaceStopped
	}
	return nil
}

// SpaceWork returns reference counts, never work payloads or identifiers.
func (b *Bus) SpaceWork(ctx context.Context, tx *sql.Tx, space string) (api.SpaceWork, error) {
	var w api.SpaceWork
	err := tx.QueryRowContext(ctx, `SELECT
 (SELECT count(*) FROM jobs WHERE space_id=?1 AND state='queued'),
 (SELECT count(*) FROM jobs WHERE space_id=?1 AND state='leased'),
 (SELECT count(*) FROM outbox WHERE space_id=?1 AND state='pending'),
 (SELECT count(*) FROM module_requests WHERE space_id=?1 AND received_at IS NULL AND abandoned_at IS NULL),
 (SELECT count(*) FROM jobs WHERE space_id=?1 AND state IN ('verify','review'))+
 (SELECT count(*) FROM outbox WHERE space_id=?1 AND state='review')`, space).
		Scan(&w.Queued, &w.Leased, &w.Events, &w.Receipts, &w.Review)
	return w, err
}

// SetSpaceState runs after the owner has validated the administrator, revision,
// review ticket and all module drains under the single writer. Mark leases as
// stopped without erasing their original owner or invalidating a late result.
// Drop retryable work that no worker has ever claimed. A previous attempt or
// an external query/manual intent always requires explicit reconciliation.
func (b *Bus) SetSpaceState(ctx context.Context, tx *sql.Tx, space, next string) error {
	if err := b.running(ctx, tx); err != nil {
		return err
	}
	current, _, err := b.SpaceState(ctx, tx, space)
	if err != nil {
		return err
	}
	switch {
	case current == SpaceActive && next == SpaceDraining:
		if _, err = tx.ExecContext(ctx, `UPDATE jobs SET stopped=1,
   state=CASE WHEN state='leased' THEN state WHEN recovery='query' THEN 'verify'
              WHEN recovery='retry' AND attempts=0 THEN 'failed' ELSE 'review' END
   WHERE space_id=? AND state IN ('queued','leased')`, space); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "UPDATE outbox SET state='review' WHERE space_id=? AND state='pending'", space); err != nil {
			return err
		}
	case current == SpaceDraining && next == SpaceArchived:
		w, err := b.SpaceWork(ctx, tx, space)
		if err != nil {
			return err
		}
		if w != (api.SpaceWork{}) {
			return ErrReview
		}
	case (current == SpaceDraining || current == SpaceArchived) && next == SpaceActive:
	default:
		return ErrInvalid
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO platform_space_states(space_id,state,changed_at) VALUES(?,?,?)
  ON CONFLICT(space_id) DO UPDATE SET state=excluded.state,changed_at=excluded.changed_at,
  resumed_at=CASE WHEN excluded.state='active' THEN excluded.changed_at ELSE resumed_at END`, space, next, b.Now().UnixMilli())
	return err
}

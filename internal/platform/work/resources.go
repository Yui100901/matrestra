package work

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"strings"
)

// QueuedJob is a snapshot in the caller's transaction. Only the owner can
// decide whether a change to its pending work requires a new resource set.
func (b *Bus) QueuedJob(ctx context.Context, tx *sql.Tx, space, id string) (bool, error) {
	var queued bool
	err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM jobs WHERE space_id=? AND id=? AND state='queued' AND stopped=0)", space, id).Scan(&queued)
	return queued, err
}

// SetQueuedResources replaces the exclusive resources of one exact job in
// the enqueue or cancellation transaction. Keys are opaque outside the owner
// and shared across spaces on the same route. Never store the input in jobs.
func (b *Bus) SetQueuedResources(ctx context.Context, tx *sql.Tx, t Trace, route Route, id string, keys []string) error {
	if len(keys) > 64 {
		return ErrInvalid
	}
	encoded := make([]string, len(keys))
	seen := make(map[string]bool, len(keys))
	for i, key := range keys {
		if key == "" || len(key) > 512 || seen[key] {
			return ErrInvalid
		}
		seen[key] = true
		sum := sha256.Sum256([]byte(key))
		encoded[i] = hex.EncodeToString(sum[:])
	}
	return updated(tx.ExecContext(ctx, `UPDATE jobs SET resource_keys=? WHERE id=? AND module=? AND kind=?
 AND space_id=? AND actor=? AND subject=? AND target=? AND cause=? AND state='queued' AND stopped=0`,
		strings.Join(encoded, ","), id, route.Module, route.Name, t.Space, t.Actor, t.Subject, t.Target, t.Cause))
}

type reservations struct {
	all  bool
	keys map[string]bool
}

// Mark even a blocked wave's other keys. A stream of later single-target jobs
// must not starve an older multi-target wave. Unrelated routes and targets
// can still run. Legacy jobs without metadata drain serially on their route.
func (r *reservations) reserve(raw sql.NullString) bool {
	if !raw.Valid {
		free := !r.all && len(r.keys) == 0
		r.all = true
		return free
	}
	if raw.String == "" {
		return true
	}
	if r.keys == nil {
		r.keys = make(map[string]bool)
	}
	free := !r.all
	for key := range strings.SplitSeq(raw.String, ",") {
		if r.keys[key] {
			free = false
		}
		r.keys[key] = true
	}
	return free
}

// Both scans run under the same serialized writer as the lease. No waiting
// job consumes a worker, an attempt, a retry delay or an audit entry.
func candidate(ctx context.Context, tx *sql.Tx, now int64) (string, error) {
	held := make(map[Route]*reservations)
	reserve := func(route Route, raw sql.NullString) bool {
		if held[route] == nil {
			held[route] = &reservations{}
		}
		return held[route].reserve(raw)
	}
	leases, err := tx.QueryContext(ctx, "SELECT module,kind,resource_keys FROM jobs WHERE state='leased'")
	if err != nil {
		return "", err
	}
	defer leases.Close()
	for leases.Next() {
		var route Route
		var keys sql.NullString
		if err := leases.Scan(&route.Module, &route.Name, &keys); err != nil {
			return "", err
		}
		reserve(route, keys)
	}
	if err := leases.Err(); err != nil {
		return "", err
	}
	// The jobs_due index orders equal millisecond timestamps by insertion
	// rowid. Random public job identifiers cannot establish FIFO order.
	rows, err := tx.QueryContext(ctx, `SELECT id,module,kind,resource_keys FROM jobs
 WHERE state='queued' AND stopped=0 AND due_at<=?
 AND NOT EXISTS (SELECT 1 FROM platform_space_states x WHERE x.space_id=jobs.space_id AND x.state!='active')
 AND NOT EXISTS (SELECT 1 FROM module_states s WHERE s.module=jobs.module AND s.state!='enabled')
 ORDER BY priority DESC,due_at,created_at,rowid`, now)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var route Route
		var keys sql.NullString
		if err := rows.Scan(&id, &route.Module, &route.Name, &keys); err != nil {
			return "", err
		}
		if reserve(route, keys) {
			return id, nil
		}
	}
	return "", rows.Err()
}

package work

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"time"
)

// Retry is for idempotent operations. Query and Manual never resend an
// operation whose external outcome is unknown.
const (
	Retry     = "retry"
	Query     = "query"
	Manual    = "manual"
	Normal    = 0
	Heartbeat = 1
	Receipt   = 2
)

var ErrLease = errors.New("lease expired or superseded")

// ErrRejected is for local commands whose authorization definitively failed
// before any external effect. A denial cannot be retried as a lost receipt.
var ErrRejected = errors.New("local command rejected")

// ErrUnconfirmed commits the provider's review record but leaves its exact
// job awaiting an independent outcome check. It never schedules a retry.
var ErrUnconfirmed = errors.New("external result requires verification")

type Spec struct {
	Module, Kind, Recovery string
	Priority               int
}
type Job struct {
	Spec
	Trace
	ID, Holder string
	Generation int64
	Attempts   int
	stopped    bool
}

func (b *Bus) Enqueue(ctx context.Context, tx *sql.Tx, t Trace, s Spec, due time.Time) (string, error) {
	if !valid(s.Module, s.Kind) || s.Priority < Normal || s.Priority > Receipt || !(s.Recovery == Retry || s.Recovery == Query || s.Recovery == Manual) {
		return "", ErrInvalid
	}
	if err := b.running(ctx, tx); err != nil {
		return "", err
	}
	if err := b.gate(ctx, tx, s.Module); err != nil {
		return "", err
	}
	if err := b.RequireSpace(ctx, tx, t.Space); err != nil {
		return "", err
	}
	var n int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM jobs WHERE state IN ('queued','leased')").Scan(&n); err != nil {
		return "", err
	}
	// Reserve the last slot for acknowledgements and heartbeats.
	if n >= b.Limit || (s.Priority == Normal && n > 0 && n == b.Limit-1) {
		return "", ErrFull
	}
	id := rand.Text()
	_, err := tx.ExecContext(ctx, `INSERT INTO jobs(id,module,kind,space_id,actor,subject,target,cause,priority,recovery,state,created_at,due_at)
 VALUES(?,?,?,?,?,?,?,?,?,?,'queued',?,?)`, id, s.Module, s.Kind, t.Space, t.Actor, t.Subject, t.Target, t.Cause, s.Priority, s.Recovery, b.Now().UnixMilli(), due.UnixMilli())
	if err != nil {
		return "", err
	}
	if err := b.Audit(ctx, tx, t, "job.enqueue", "ok"); err != nil {
		return "", err
	}
	return id, nil
}

func (b *Bus) Submit(ctx context.Context, t Trace, s Spec) (string, error) {
	var id string
	err := b.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var err error
		id, err = b.Enqueue(ctx, tx, t, s, b.Now())
		return err
	})
	if err != nil {
		return "", err
	}
	return id, nil
}

const jobFields = `id,module,kind,space_id,actor,subject,target,cause,priority,recovery,holder,generation,attempts,stopped`

type scanner interface{ Scan(...any) error }

func readJob(row scanner) (Job, error) {
	var j Job
	err := row.Scan(&j.ID, &j.Module, &j.Kind, &j.Space, &j.Actor, &j.Subject, &j.Target, &j.Cause, &j.Priority, &j.Recovery, &j.Holder, &j.Generation, &j.Attempts, &j.stopped)
	return j, err
}

func (b *Bus) expire(ctx context.Context, tx *sql.Tx, now time.Time) error {
	rows, err := tx.QueryContext(ctx, "SELECT "+jobFields+` FROM jobs WHERE state='leased' AND lease_until<=? ORDER BY lease_until LIMIT 64`, now.UnixMilli())
	if err != nil {
		return err
	}
	defer rows.Close()
	var expired []Job
	for rows.Next() {
		j, err := readJob(rows)
		if err != nil {
			return err
		}
		expired = append(expired, j)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, j := range expired {
		if err := b.fail(ctx, tx, j, now, true); err != nil {
			return err
		}
	}
	return nil
}

func (b *Bus) fail(ctx context.Context, tx *sql.Tx, j Job, now time.Time, lost bool) error {
	next := "review"
	due := now
	if j.Recovery == Query {
		next = "verify"
	}
	if !j.stopped && j.Recovery == Retry && j.Attempts < b.MaxAttempts {
		// Losing an in-flight lease during drain cannot open a new admission.
		if err := b.gate(ctx, tx, j.Module); err == nil {
			next = "queued"
		} else if !errors.Is(err, ErrUnavailable) {
			return err
		}
		if !lost {
			due = now.Add(time.Second << min(j.Attempts-1, 6))
		}
	}
	_, err := tx.ExecContext(ctx, "UPDATE jobs SET state=?,holder='',lease_until=0,due_at=? WHERE id=?", next, due.UnixMilli(), j.ID)
	if err != nil {
		return err
	}
	action := "job.failed"
	if lost {
		action = "job.lost"
	}
	return b.Audit(ctx, tx, j.Trace, action, "unknown")
}

func (b *Bus) Claim(ctx context.Context, holder string, ttl time.Duration) (Job, error) {
	if !valid(holder) || ttl < time.Millisecond {
		return Job{}, ErrInvalid
	}
	var claimed Job
	err := b.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if err := b.running(ctx, tx); err != nil {
			return err
		}
		now := b.Now()
		if err := b.expire(ctx, tx, now); err != nil {
			return err
		}
		j, err := readJob(tx.QueryRowContext(ctx, "SELECT "+jobFields+` FROM jobs
   WHERE state='queued' AND stopped=0 AND due_at<=?
   AND NOT EXISTS (SELECT 1 FROM platform_space_states x WHERE x.space_id=jobs.space_id AND x.state!='active')
   AND NOT EXISTS
   (SELECT 1 FROM module_states s WHERE s.module=jobs.module AND s.state!='enabled')
   ORDER BY priority DESC,due_at,created_at,id LIMIT 1`, now.UnixMilli()))
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := b.gate(ctx, tx, j.Module); err != nil {
			return err
		}
		j.Holder = holder
		j.Generation++
		j.Attempts++
		_, err = tx.ExecContext(ctx, `UPDATE jobs SET state='leased',holder=?,generation=?,attempts=?,lease_until=? WHERE id=?`, holder, j.Generation, j.Attempts, now.Add(ttl).UnixMilli(), j.ID)
		if err != nil {
			return err
		}
		claimed = j
		return b.Audit(ctx, tx, j.Trace, "job.lease", "ok")
	})
	if err != nil {
		return Job{}, err
	}
	if claimed.ID == "" {
		return Job{}, sql.ErrNoRows
	}
	return claimed, nil
}

func (b *Bus) withLease(ctx context.Context, lease Job, fn func(context.Context, *sql.Tx, Job) error) error {
	return b.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if err := b.running(ctx, tx); err != nil {
			return err
		}
		j, err := readJob(tx.QueryRowContext(ctx, "SELECT "+jobFields+` FROM jobs WHERE id=? AND state='leased'
    AND holder=? AND generation=? AND lease_until>?`, lease.ID, lease.Holder, lease.Generation, b.Now().UnixMilli()))
		if errors.Is(err, sql.ErrNoRows) {
			return ErrLease
		}
		if err != nil {
			return err
		}
		if j.Trace != lease.Trace || j.Spec != lease.Spec {
			return ErrLease
		}
		return fn(ctx, tx, j)
	})
}

func updated(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrLease
	}
	return nil
}

func (b *Bus) Renew(ctx context.Context, j Job, ttl time.Duration) error {
	if ttl < time.Millisecond {
		return ErrInvalid
	}
	return b.withLease(ctx, j, func(ctx context.Context, tx *sql.Tx, current Job) error {
		if current.stopped {
			return ErrLease
		}
		now := b.Now()
		return updated(tx.ExecContext(ctx, "UPDATE jobs SET lease_until=? WHERE id=? AND lease_until>?", now.Add(ttl).UnixMilli(), current.ID, now.UnixMilli()))
	})
}

// Finish fences both before and after the local callback. If the lease expires
// while applying a result, the entire transaction, including that result, rolls back.
func (b *Bus) Finish(ctx context.Context, j Job, apply Command) error {
	return b.withLease(ctx, j, func(ctx context.Context, tx *sql.Tx, current Job) error {
		state, action, outcome := "done", "job.done", "ok"
		if apply != nil {
			if _, err := tx.ExecContext(ctx, "SAVEPOINT local_result"); err != nil {
				return err
			}
			if err := apply(ctx, tx); errors.Is(err, ErrRejected) {
				if _, err := tx.ExecContext(ctx, "ROLLBACK TO local_result"); err != nil {
					return err
				}
				state, action, outcome = "failed", "job.reject", "denied"
			} else if errors.Is(err, ErrUnconfirmed) {
				state, action, outcome = "verify", "job.verify", "unknown"
			} else if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "RELEASE local_result"); err != nil {
				return err
			}
		}
		if err := b.Audit(ctx, tx, current.Trace, action, outcome); err != nil {
			return err
		}
		return updated(tx.ExecContext(ctx, `UPDATE jobs SET state=?,holder='',lease_until=0 WHERE id=?
    AND state='leased' AND holder=? AND generation=? AND lease_until>?`,
			state, current.ID, current.Holder, current.Generation, b.Now().UnixMilli()))
	})
}

func (b *Bus) Fail(ctx context.Context, j Job) error {
	return b.withLease(ctx, j, func(ctx context.Context, tx *sql.Tx, current Job) error {
		return b.fail(ctx, tx, current, b.Now(), false)
	})
}

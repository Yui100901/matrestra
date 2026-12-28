package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func (s *Service) registerExternalJobs(w *work.Worker) {
	w.Handlers[work.Route{Module: "delivery", Name: "external_tick"}] = s.externalTick
	w.Timers = append(w.Timers, work.Schedule{ID: "delivery.external", EnabledOnly: true, Spec: work.Spec{Module: "delivery", Kind: "external_tick", Recovery: work.Retry},
		Every: 5 * time.Second, Due: func(ctx context.Context, tx *sql.Tx, now time.Time) (bool, error) {
			var due bool
			stopped, maskErr := s.Bus.ScheduleExclusions(ctx, tx)
			if maskErr != nil {
				return false, maskErr
			}
			err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM delivery_external_jobs WHERE instr(?, '|'||space_id||'|')=0 AND (enabled=1 AND retired=0 AND wake_at<=?))`, stopped, now.UnixMilli()).Scan(&due)
			return due, err
		}})
}

func pauseExternal(ctx context.Context, tx *sql.Tx, id string, revoke bool) error {
	if _, err := tx.ExecContext(ctx, `UPDATE delivery_external_jobs SET enabled=0,next_due=0,wake_at=0,revision=revision+1,
 digest=CASE WHEN ? THEN NULL ELSE digest END WHERE id=?`, revoke, id); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE delivery_external_cycles SET state='paused' WHERE job_id=? AND state='waiting'`, id)
	return err
}

// A timer only updates local cycle records. It cannot invoke an external job.
func (s *Service) externalTick(_ context.Context, _ work.Job) (work.Command, error) {
	return func(ctx context.Context, tx *sql.Tx) error {
		now := s.Bus.Now().UnixMilli()
		stopped, maskErr := s.Bus.ScheduleExclusions(ctx, tx)
		if maskErr != nil {
			return maskErr
		}
		rows, err := tx.QueryContext(ctx, `SELECT id FROM delivery_external_jobs WHERE instr(?, '|'||space_id||'|')=0 AND (enabled=1 AND retired=0 AND wake_at<=?) ORDER BY wake_at,id LIMIT 32`, stopped, now)
		if err != nil {
			return err
		}
		defer rows.Close()
		var ids []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return err
			}
			ids = append(ids, id)
		}
		if err = rows.Err(); err != nil {
			return err
		}
		for _, id := range ids {
			j, err := externalRecordByID(ctx, tx, id, "")
			if errors.Is(err, access.ErrDenied) {
				if err = pauseExternal(ctx, tx, id, true); err != nil {
					return err
				}
				continue
			}
			if err != nil {
				return err
			}
			err = s.externalAccess(ctx, tx, j.actor, j.ExternalJobScope, true)
			if errors.Is(err, access.ErrDenied) || errors.Is(err, access.ErrConflict) {
				if err = pauseExternal(ctx, tx, id, true); err != nil {
					return err
				}
				if err = s.Bus.Audit(ctx, tx, j.actor.Trace(id), "delivery.external.blocked", "denied"); err != nil {
					return err
				}
				continue
			}
			if err != nil {
				return err
			}
			if _, err = s.advanceExternal(ctx, tx, j, now); err != nil {
				return err
			}
		}
		return nil
	}, nil
}

func ensureExternalCycle(ctx context.Context, tx *sql.Tx, j externalRecord, due int64) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO delivery_external_cycles(job_id,due,deadline,state) VALUES(?,?,?,'waiting')
 ON CONFLICT(job_id,due) DO NOTHING`, j.ID, due, due+int64(j.GraceMinutes)*time.Minute.Milliseconds())
	return err
}

func (s *Service) externalNotice(ctx context.Context, tx *sql.Tx, j externalRecord, due int64, kind string, at int64) error {
	rows, err := tx.QueryContext(ctx, `SELECT member_id,actor FROM delivery_external_subscriptions WHERE job_id=?`, j.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var member string
		var raw []byte
		var a access.Subject
		if err := rows.Scan(&member, &raw); err != nil {
			return err
		}
		if err := json.Unmarshal(raw, &a); err != nil {
			return err
		}
		if a.Space != j.space || a.Member != member {
			continue
		}
		err := s.externalAccess(ctx, tx, a, j.ExternalJobScope, false)
		if errors.Is(err, access.ErrDenied) || errors.Is(err, access.ErrConflict) {
			continue
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO delivery_external_notices(job_id,member_id,due,recovery,kind,at)
 VALUES(?,?,?,?,?,?) ON CONFLICT DO NOTHING`, j.ID, member, due, kind == "recovered", kind, at); err != nil {
			return err
		}
	}
	return rows.Err()
}

// Advance from the scheduled time, not the reporting time. Large backlogs
// remain due for the next bounded worker pass.
func (s *Service) advanceExternal(ctx context.Context, tx *sql.Tx, j externalRecord, at int64) (int64, error) {
	next := j.NextDue
	if !j.Enabled || next <= 0 {
		return 0, access.ErrConflict
	}
	for i := 0; next <= at && i < 32; i++ {
		if err := ensureExternalCycle(ctx, tx, j, next); err != nil {
			return 0, err
		}
		var err error
		next, err = externalNext(j.Cron, j.TimeZone, j.GraceMinutes, next)
		if err != nil {
			return 0, err
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT due FROM delivery_external_cycles WHERE job_id=? AND state='waiting' AND deadline<=? ORDER BY due LIMIT 64`, j.ID, at)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var overdue []int64
	for rows.Next() {
		var due int64
		if err := rows.Scan(&due); err != nil {
			return 0, err
		}
		overdue = append(overdue, due)
	}
	if err = rows.Err(); err != nil {
		return 0, err
	}
	for _, due := range overdue {
		if _, err := tx.ExecContext(ctx, `UPDATE delivery_external_cycles SET state='missed',abnormal_at=deadline WHERE job_id=? AND due=?`, j.ID, due); err != nil {
			return 0, err
		}
		if err := s.externalNotice(ctx, tx, j, due, "missed", at); err != nil {
			return 0, err
		}
	}
	_, err = tx.ExecContext(ctx, `UPDATE delivery_external_jobs SET next_due=?,wake_at=min(?,coalesce(
 (SELECT min(deadline) FROM delivery_external_cycles WHERE job_id=? AND state='waiting'),?)) WHERE id=?`, next, next, j.ID, next, j.ID)
	return next, err
}

func (s *Service) applyExternal(ctx context.Context, tx *sql.Tx, j externalRecord, due int64, result string, at int64) error {
	var current string
	var deadline, abnormal, recovered int64
	if err := tx.QueryRowContext(ctx, `SELECT state,deadline,abnormal_at FROM delivery_external_cycles WHERE job_id=? AND due=?`, j.ID, due).
		Scan(&current, &deadline, &abnormal); err != nil {
		return err
	}
	if current == "paused" || current == "success" || current == "recovered" {
		return nil
	}
	if abnormal == 0 && at >= deadline {
		abnormal = deadline
		if err := s.externalNotice(ctx, tx, j, due, "missed", at); err != nil {
			return err
		}
	}
	if result == "failed" && abnormal == 0 {
		abnormal = at
		if err := s.externalNotice(ctx, tx, j, due, "failed", at); err != nil {
			return err
		}
	}
	if result == "success" && abnormal != 0 {
		result, recovered = "recovered", at
		if err := s.externalNotice(ctx, tx, j, due, "recovered", at); err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, `UPDATE delivery_external_cycles SET state=?,abnormal_at=?,recovered_at=? WHERE job_id=? AND due=?`, result, abnormal, recovered, j.ID, due)
	return err
}

// An explicit planned time is never silently reassigned. With overlapping
// windows or unresolved incidents an unkeyed receipt awaits a human decision.
func externalSlot(ctx context.Context, tx *sql.Tx, j externalRecord, planned, next, at int64) (int64, error) {
	if planned != 0 {
		create := planned == next
		if planned > next && planned <= at && planned%60000 == 0 {
			valid, err := externalNext(j.Cron, j.TimeZone, j.GraceMinutes, planned-1)
			if err != nil {
				return 0, err
			}
			create = valid == planned
		}
		if create {
			if err := ensureExternalCycle(ctx, tx, j, planned); err != nil {
				return 0, err
			}
		}
		var eligible bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM delivery_external_cycles WHERE job_id=? AND due=? AND state<>'paused')`, j.ID, planned).Scan(&eligible); err != nil {
			return 0, err
		}
		if eligible {
			return planned, nil
		}
		return 0, nil
	}
	if next <= at {
		return 0, nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT state,due,deadline FROM delivery_external_cycles WHERE job_id=? AND state IN ('waiting','missed','failed') ORDER BY due DESC LIMIT 2`, j.ID)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	count := 0
	var state string
	var due, deadline int64
	for rows.Next() {
		if err := rows.Scan(&state, &due, &deadline); err != nil {
			return 0, err
		}
		count++
	}
	if err = rows.Err(); err != nil {
		return 0, err
	}
	if count == 1 && state == "waiting" && due <= at && at < deadline {
		return due, nil
	}
	if count == 0 {
		var exists bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM delivery_external_cycles WHERE job_id=?)`, j.ID).Scan(&exists); err != nil {
			return 0, err
		}
		if !exists {
			return next, ensureExternalCycle(ctx, tx, j, next)
		}
	}
	return 0, nil
}

package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/Yui100901/matrestra/internal/modules/engine/domain"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

// A trigger slot may have fired since the backup, along with its successors.
// Keep definitions, but require fresh authorization for each trigger. Stop
// unfinished runs without evaluating an edge or starting another attempt.
func BeforeResume(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, `UPDATE engine_rules SET enabled=0,next_at=0,revision=revision+1 WHERE enabled=1`); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT space_id FROM engine_runs WHERE status='running'
 UNION SELECT space_id FROM engine_dispatch`)
	if err != nil {
		return err
	}
	defer rows.Close()
	var spaces []string
	for rows.Next() {
		var space string
		if err := rows.Scan(&space); err != nil {
			return err
		}
		spaces = append(spaces, space)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	now := time.Now().UnixMilli()
	for _, space := range spaces {
		if err := stopRuns(ctx, tx, space, now, true); err != nil {
			return err
		}
	}
	return nil
}

// Stop unsent branches immediately. A step that crossed the admission fence
// remains unresolved until an authentic receipt arrives. Neither cancellation
// nor settlement here is allowed to activate an edge, retry or upstream rule.
func DrainSpace(ctx context.Context, tx *sql.Tx, space string, now int64) error {
	return stopRuns(ctx, tx, space, now, false)
}

// A restored queued attempt may have run after the backup. A matching
// offline confirmation is evidence of the effect, not a step result.
func keepCheckedAttempts(ctx context.Context, tx *sql.Tx, x *execution, now int64) error {
	tasks, err := reviewAttempts(ctx, tx, x)
	if err != nil {
		return err
	}
	for _, task := range tasks {
		if task.Status != "queued" {
			continue
		}
		checked, err := work.JobChecked(ctx, tx, x.trace(), stepRoute, task.Operation)
		if err != nil {
			return err
		}
		if checked {
			if _, err := tx.ExecContext(ctx, `UPDATE engine_attempts SET status='review',finished_at=?
 WHERE space_id=? AND run_id=? AND job=? AND status='queued'`, now, x.ActorRecord.Space, x.ID, task.Operation); err != nil {
				return err
			}
		}
	}
	return nil
}

func stopRuns(ctx context.Context, tx *sql.Tx, space string, now int64, restored bool) error {
	rows, err := tx.QueryContext(ctx, "SELECT id FROM engine_runs WHERE space_id=? AND status IN ('running','review')", space)
	if err != nil {
		return err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, id)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		x, err := load(ctx, tx, space, id)
		if err != nil {
			return err
		}
		if restored {
			if err := keepCheckedAttempts(ctx, tx, &x, now); err != nil {
				return err
			}
		}
		if _, err = tx.ExecContext(ctx, `UPDATE engine_attempts SET status=CASE WHEN status='queued' THEN 'cancelled' ELSE 'review' END,finished_at=?
   WHERE space_id=? AND run_id=? AND status IN ('queued','running','query','verify')`, now, space, id); err != nil {
			return err
		}
		for i := range x.State.Steps {
			step := &x.State.Steps[i]
			switch step.Status {
			case "pending", "running", "waiting":
				var pending bool
				if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM engine_attempts WHERE space_id=? AND run_id=? AND node=? AND iteration=? AND status='review')`, space, id, step.Node, step.Iteration).Scan(&pending); err != nil {
					return err
				}
				step.Status, step.Reason = "cancelled", "cancelled"
				if pending {
					step.Status, step.Reason = "review", "unconfirmed"
				}
			}
		}
		if err := saveStopped(ctx, tx, &x, now); err != nil {
			return err
		}
		if x.Status == "review" {
			if err := requestRunChecks(ctx, tx, &x); err != nil {
				return err
			}
		}
	}
	_, err = tx.ExecContext(ctx, "DELETE FROM engine_dispatch WHERE space_id=?", space)
	return err
}

func saveStopped(ctx context.Context, tx *sql.Tx, x *execution, now int64) error {
	x.Status, x.FinishedAt = "cancelled", now
	for _, step := range x.State.Steps {
		if step.Status == "review" {
			x.Status, x.FinishedAt = "review", 0
			break
		}
	}
	raw, err := json.Marshal(x.State)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE engine_runs SET status=?,snapshot=?,updated_at=?,finished_at=? WHERE space_id=? AND id=?`, x.Status, raw, now, x.FinishedAt, x.ActorRecord.Space, x.ID)
	return err
}

func (s *Service) stoppedResult(ctx context.Context, tx *sql.Tx, j work.Job, x *execution, p pending, res domain.Result) error {
	if x.ActorRecord.Space != j.Space || x.ActorRecord.Principal != j.Actor || x.Actor != j.Subject || x.Cause != j.Cause {
		return work.ErrLease
	}
	step := x.State.Step(p.op.Dispatch.Node.ID)
	if step == nil || step.Iteration != p.op.Dispatch.Iteration || step.Status != "review" {
		return work.ErrLease
	}
	if _, external := p.adapter.(externalAdapter); !external {
		res = domain.Result{Status: "cancelled", Reason: "cancelled"}
	}
	now := s.Bus.Now().UnixMilli()
	result, err := tx.ExecContext(ctx, `UPDATE engine_attempts SET status=?,finished_at=?
  WHERE space_id=? AND run_id=? AND job=? AND generation=? AND node=? AND iteration=? AND status='review'`,
		res.Status, now, j.Space, j.Target, j.ID, j.Generation, step.Node, step.Iteration)
	if err != nil {
		return err
	}
	if count, err := result.RowsAffected(); err != nil || count != 1 {
		return work.ErrLease
	}
	step.Status, step.Reason = res.Status, res.Reason
	if err = saveStopped(ctx, tx, x, now); err != nil {
		return err
	}
	outcome := "ok"
	if res.Status == "review" {
		outcome = "unknown"
	}
	if err := s.Bus.Audit(ctx, tx, j.Trace, "engine.receipt."+res.Status, outcome); err != nil {
		return err
	}
	if res.Status == "review" {
		return work.ErrUnconfirmed
	}
	return nil
}

func ResumeSpace(ctx context.Context, tx *sql.Tx, space string, now int64) error {
	rows, err := tx.QueryContext(ctx, "SELECT id FROM engine_rules WHERE space_id=? AND enabled=1 AND source='CRON' AND next_at BETWEEN 1 AND ?", space, now)
	if err != nil {
		return err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, id)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		r, err := readRule(ctx, tx, space, id)
		if err != nil {
			return err
		}
		next, err := domain.NextTick(r.Spec.Cron, r.Spec.Zone, time.UnixMilli(now))
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "UPDATE engine_rules SET next_at=? WHERE space_id=? AND id=?", next, space, id); err != nil {
			return err
		}
	}
	return nil
}

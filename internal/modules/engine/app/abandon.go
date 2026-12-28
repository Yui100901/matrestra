package app

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func reviewAttempts(ctx context.Context, tx *sql.Tx, x *execution) ([]api.StepAttempt, error) {
	rows, err := tx.QueryContext(ctx, `SELECT job,status FROM engine_attempts WHERE space_id=? AND run_id=? AND status IN ('queued','running','query','verify','review')`, x.ActorRecord.Space, x.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var tasks []api.StepAttempt
	for rows.Next() {
		var v api.StepAttempt
		if err := rows.Scan(&v.Operation, &v.Status); err != nil {
			return nil, err
		}
		tasks = append(tasks, v)
	}
	return tasks, rows.Err()
}

func requestRunChecks(ctx context.Context, tx *sql.Tx, x *execution) error {
	tasks, err := reviewAttempts(ctx, tx, x)
	if err != nil {
		return err
	}
	for _, task := range tasks {
		if task.Status == "review" {
			if err := work.RequestJobCheck(ctx, tx, x.trace(), stepRoute, task.Operation); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Service) canAbandon(ctx context.Context, tx *sql.Tx, a access.Subject, x *execution, tasks []api.StepAttempt) (bool, error) {
	if x.Status != "review" && x.Status != "cancelled" {
		return false, nil
	}
	ready, found := true, false
	for i, task := range tasks {
		switch task.Status {
		case "queued", "running", "query", "verify":
			ready = false
		case "review":
			found = true
			checked, err := work.JobChecked(ctx, tx, x.trace(), stepRoute, task.Operation)
			if err != nil {
				return false, err
			}
			tasks[i].Checked = checked
			ready = ready && checked
		}
	}
	if !ready || !found || x.Status != "review" || x.Actor != a.Member || x.ActorRecord.Principal != a.Principal || x.ActorRecord.Space != a.Space {
		return false, nil
	}
	if err := s.Demand(ctx, tx, "engine.run", contract.Scope(x.GraphID)); err != nil {
		if errors.Is(err, access.ErrDenied) {
			return false, nil
		}
		return false, err
	}
	return work.JobsSettled(ctx, tx, x.trace(), stepRoute)
}

// Abandon closes the coordinator only. It cannot certify an external effect,
// modify a step result, release another module's lock or launch a successor.
func (s *Service) Abandon(ctx context.Context, ref api.RunRef) error {
	return s.Run(ctx, "engine.abandon", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		x, err := load(ctx, tx, a.Space, ref.ID)
		if err != nil {
			return err
		}
		for _, point := range []string{"engine.read", "engine.run"} {
			if err := s.Demand(ctx, tx, point, contract.Scope(x.GraphID)); err != nil {
				return err
			}
		}
		if x.Actor != a.Member || x.ActorRecord.Principal != a.Principal || x.ActorRecord.Space != a.Space {
			return access.ErrDenied
		}
		tasks, err := reviewAttempts(ctx, tx, &x)
		if err != nil {
			return err
		}
		allowed, err := s.canAbandon(ctx, tx, a, &x, tasks)
		if err != nil {
			return err
		}
		if !allowed {
			return access.ErrConflict
		}
		x.Status = "cancelled"
		if err := s.persist(ctx, tx, &x); err != nil {
			return err
		}
		return s.Bus.Audit(ctx, tx, x.trace(), "engine.review.closed", "ok")
	})
}

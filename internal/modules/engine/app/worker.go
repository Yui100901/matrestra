package app

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/modules/engine/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

// Operation.Job.ID is stable across lease generations. An adapter must recheck
// actual targets and its declared permissions in Authorize, and never put
// credentials in outputs. Execute and Lookup run outside SQL transactions.
type Operation struct {
	contract.Task
	Dispatch domain.Dispatch
}
type Adapter interface {
	Authorize(context.Context, *sql.Tx, Operation) error
}
type externalAdapter interface {
	Adapter
	Execute(context.Context, Operation) (domain.Result, error)
	Lookup(context.Context, Operation) (domain.Result, error)
}

// localAdapter never does network I/O. The read, any local notification,
// and the result of this step must share the final fenced transaction.
type localAdapter interface {
	Adapter
	Validate(api.GraphNode) string
	Commit(context.Context, *sql.Tx, Operation) (domain.Result, error)
}
type Provider struct {
	Spec    api.StepSpec
	Handler Adapter
}
type versionKey struct {
	kind    string
	version int64
}

func WithProviders(rt access.Runtime, providers ...Provider) (*Service, error) {
	s, err := New(rt)
	if err != nil {
		return nil, err
	}
	if err := s.Install(providers...); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Service) Register(w *work.Worker) {
	s.registerRules(w)
	w.Handlers[stepRoute] = s.step
	w.Parallelism = max(w.Parallelism, 4)
}

type pending struct {
	op      Operation
	adapter Adapter
	mode    string
}

func (s *Service) prepare(ctx context.Context, tx *sql.Tx, j work.Job, p *pending) error {
	x, err := load(ctx, tx, j.Space, j.Target)
	if err != nil {
		return err
	}
	if x.Status != "running" && x.Status != "review" {
		return nil
	}
	if x.ActorRecord.Space != j.Space || x.Actor != j.Subject || x.ActorRecord.Principal != j.Actor || x.Cause != j.Cause {
		return work.ErrLease
	}
	plan, err := s.version(ctx, tx, j.Space, api.GraphRef{ID: x.GraphID, Version: x.Version})
	if err != nil {
		return err
	}
	if !plan.Available {
		return s.stop(ctx, tx, &x, "unavailable")
	}
	if err := s.Background(ctx, tx, x.ActorRecord, "engine.run", contract.Scope(x.GraphID)); err != nil {
		if errors.Is(err, access.ErrDenied) {
			return s.stop(ctx, tx, &x, "denied")
		}
		return err
	}
	if err := s.guardRule(ctx, tx, x, plan.Plan); err != nil {
		if rejection(err) != "" {
			return s.stop(ctx, tx, &x, "rule_revoked")
		}
		return err
	}
	var node, digest, state string
	var generation int64
	var iter int
	err = tx.QueryRowContext(ctx, `SELECT node,iteration,input_digest,generation,status FROM engine_attempts
  WHERE space_id=? AND run_id=? AND job=? ORDER BY generation DESC LIMIT 1`, j.Space, j.Target, j.ID).Scan(&node, &iter, &digest, &generation, &state)
	if err != nil {
		return err
	}
	if generation >= j.Generation || !slices.Contains([]string{"queued", "running", "query", "verify"}, state) {
		return work.ErrLease
	}
	d, err := x.State.Dispatch(plan.Plan, node)
	if err != nil || d.Iteration != iter || domain.ValueDigest(d.Inputs) != digest || d.DueAt > s.Bus.Now().UnixMilli() {
		return work.ErrLease
	}
	task, err := snapshot(j, &x, plan.Plan, d)
	if err != nil {
		return err
	}
	op := Operation{Task: task, Dispatch: d}
	handler := s.handlers[versionKey{d.Step.Type, d.Step.Version}]
	if d.Step.Provider != "engine" {
		if handler == nil {
			return s.stop(ctx, tx, &x, "unavailable")
		}
		if err := handler.Authorize(ctx, tx, op); err != nil {
			if errors.Is(err, access.ErrDenied) || errors.Is(err, access.ErrConflict) || errors.Is(err, work.ErrUnavailable) {
				return s.stop(ctx, tx, &x, "denied")
			}
			return err
		}
	}
	mode := "running"
	if generation > 0 {
		// A persisted attempt may already have reached its target.
		if d.Step.Recovery == "query" {
			mode = "query"
		} else if d.Step.Recovery == "manual" {
			mode = "verify"
		}
		if _, err := tx.ExecContext(ctx, "UPDATE engine_attempts SET status='lost',finished_at=? WHERE space_id=? AND job=? AND generation=?", s.Bus.Now().UnixMilli(), j.Space, j.ID, generation); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO engine_attempts(space_id,run_id,node,iteration,job,recovery,status,input_digest,generation,started_at)
   VALUES(?,?,?,?,?,?,?,?,?,?)`, j.Space, j.Target, node, iter, j.ID, d.Step.Recovery, mode, digest, j.Generation, s.Bus.Now().UnixMilli())
	} else {
		_, err = tx.ExecContext(ctx, `UPDATE engine_attempts SET generation=?,status=?,started_at=?
   WHERE space_id=? AND job=? AND generation=0`, j.Generation, mode, s.Bus.Now().UnixMilli(), j.Space, j.ID)
	}
	if err != nil {
		return err
	}
	*p = pending{op: op, adapter: handler, mode: mode}
	if st := x.State.Step(node); st.Status == "waiting" && d.Node.RetryExit75 {
		st.Status, st.Reason, st.DueAt = "running", "", 0
		return s.persist(ctx, tx, &x)
	}
	return nil
}

func (p pending) perform(ctx context.Context) domain.Result {
	external, ok := p.adapter.(externalAdapter)
	if !ok {
		// Built-ins and transaction-local steps are evaluated in the command.
		return domain.Result{Status: "success"}
	}
	unknown := domain.Result{Status: "review", Reason: "unconfirmed"}
	if p.mode == "verify" {
		return unknown
	}
	timeout := time.Duration(p.op.Dispatch.Step.Timeout) * time.Second
	call, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var res domain.Result
	var err error
	if p.mode == "query" {
		res, err = external.Lookup(call, p.op)
	} else {
		res, err = external.Execute(call, p.op)
	}
	if err != nil || call.Err() != nil {
		if p.mode == "running" && p.op.Dispatch.Step.Recovery == "query" && ctx.Err() == nil {
			check, stop := context.WithTimeout(ctx, timeout)
			defer stop()
			res, err = external.Lookup(check, p.op)
			res.TemporaryFailure = false
			if err != nil || check.Err() != nil {
				return unknown
			}
		} else if p.op.Dispatch.Step.Recovery == "recompute" {
			if call.Err() != nil {
				return domain.Result{Status: "timeout", Reason: "deadline"}
			}
			return domain.Result{Status: "failed", Reason: "provider_failed"}
		} else {
			return unknown
		}
	}
	// Never persist free-form adapter errors, remote output or unknown status.
	if !slices.Contains([]string{"success", "failed", "partial", "timeout"}, res.Status) {
		return unknown
	}
	res.Reason = ""
	return res
}
func (s *Service) step(ctx context.Context, j work.Job) (work.Command, error) {
	var p pending
	if err := s.Bus.Admit(ctx, j, func(ctx context.Context, tx *sql.Tx) error { return s.prepare(ctx, tx, j, &p) }); err != nil {
		return nil, err
	}
	if p.mode == "" {
		return nil, nil
	}
	result := p.perform(ctx)
	return func(ctx context.Context, tx *sql.Tx) error {
		x, err := load(ctx, tx, j.Space, j.Target)
		if err != nil {
			return err
		}
		if stopped, err := s.Bus.ReceiptOnly(ctx, tx, j); err != nil {
			return err
		} else if stopped {
			return s.stoppedResult(ctx, tx, j, &x, p, result)
		}
		if x.Status != "running" && x.Status != "review" {
			return nil
		}
		plan, err := s.version(ctx, tx, j.Space, api.GraphRef{ID: x.GraphID, Version: x.Version})
		if err != nil {
			return err
		}
		if !plan.Available {
			return s.stop(ctx, tx, &x, "unavailable")
		}
		if err := s.Background(ctx, tx, x.ActorRecord, "engine.run", contract.Scope(x.GraphID)); err != nil {
			if errors.Is(err, access.ErrDenied) {
				return s.stop(ctx, tx, &x, "denied")
			}
			return err
		}
		if err := s.guardRule(ctx, tx, x, plan.Plan); err != nil {
			if rejection(err) != "" {
				return s.stop(ctx, tx, &x, "rule_revoked")
			}
			return err
		}
		if p.op.Dispatch.Node.Type == "engine.call" {
			result, err = s.commitCall(ctx, tx, p.op)
			if err != nil {
				return err
			}
		}
		if local, ok := p.adapter.(localAdapter); ok {
			if x.Status != "running" {
				return s.stop(ctx, tx, &x, "unconfirmed")
			}
			err = s.GuardTask(ctx, tx, p.op.Task)
			if err == nil {
				err = local.Authorize(ctx, tx, p.op)
			}
			if errors.Is(err, access.ErrDenied) || errors.Is(err, access.ErrConflict) || errors.Is(err, work.ErrUnavailable) {
				return s.stop(ctx, tx, &x, "denied")
			}
			if err != nil {
				return err
			}
			result, err = local.Commit(ctx, tx, p.op)
			if err != nil {
				return err
			}
		}
		if err := x.State.Accept(plan.Plan, p.op.Dispatch, result); err != nil {
			return work.ErrLease
		}
		status := x.State.Step(p.op.Dispatch.Node.ID).Status
		if status == "pending" {
			status = "success"
		}
		update, err := tx.ExecContext(ctx, `UPDATE engine_attempts SET status=?,finished_at=?
   WHERE space_id=? AND run_id=? AND job=? AND generation=? AND status=?`, status, s.Bus.Now().UnixMilli(), j.Space, j.Target, j.ID, j.Generation, p.mode)
		if err != nil {
			return err
		}
		if n, err := update.RowsAffected(); err != nil || n != 1 {
			return work.ErrLease
		}
		if err := s.recordOutput(ctx, tx, x, *x.State.Step(p.op.Dispatch.Node.ID)); err != nil {
			return err
		}
		// The failed attempt, its successor and the due time commit together.
		// Recovery may reconcile an old result but cannot schedule another send.
		if p.mode == "running" && x.Status == "running" && result.TemporaryFailure {
			now := s.Bus.Now()
			if next, ok := x.State.Backoff(p.op.Dispatch, result, now); ok {
				if err := s.enqueueStep(ctx, tx, &x, next, now); err != nil {
					return err
				}
				if err := s.Bus.Audit(ctx, tx, x.trace(), "engine.retry_exit_75", "ok"); err != nil {
					return err
				}
				return s.persist(ctx, tx, &x)
			}
		}
		if err := s.advance(ctx, tx, &x, plan.Plan); err != nil {
			return err
		}
		if err := s.notifyAttempt(ctx, tx, x, j.ID, p.op.Dispatch.Node.Type); err != nil {
			return err
		}
		if status == "review" {
			return work.ErrUnconfirmed
		}
		return nil
	}, nil
}

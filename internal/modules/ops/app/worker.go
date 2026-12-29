package app

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ops/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/remote/preflight"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func (s *Service) Register(w *work.Worker) {
	w.Handlers[work.Route{Module: "ops", Name: "batch"}] = s.execute
	w.Handlers[work.Route{Module: "ops", Name: "sweep"}] = s.schedule
	w.Timers = append(w.Timers, work.Schedule{ID: "ops.clock", Spec: sweep, Every: time.Second, Due: func(ctx context.Context, tx *sql.Tx, now time.Time) (bool, error) {
		var found int
		stopped, maskErr := s.Bus.ScheduleExclusions(ctx, tx)
		if maskErr != nil {
			return false, maskErr
		}
		err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM ops_plans WHERE instr(?, '|'||space_id||'|')=0 AND (next_at>0 AND next_at<=?))", stopped, now.UnixMilli()).Scan(&found)
		return found != 0, err
	}})
}
func next(r *run) []int {
	start := 0
	for start < len(r.Results) && r.Results[start].Batch <= r.AfterBatch {
		start++
	}
	ids := domain.Next(r.Results[start:], r.Retry)
	for i := range ids {
		ids[i] += start
	}
	return ids
}
func current(ctx context.Context, tx *sql.Tx, j work.Job) (run, error) {
	r, err := load(ctx, tx, j.Space, j.Target)
	if err != nil {
		return r, err
	}
	if r.Job != j.ID || r.Cause != j.Cause || r.Frozen.Actor.Member != j.Subject || r.Frozen.Actor.Principal != j.Actor || r.Summary.Status != "running" {
		return r, work.ErrLease
	}
	return r, nil
}
func (s *Service) runAudit(ctx context.Context, tx *sql.Tx, r *run, action, target string) error {
	trace := r.Frozen.Actor.Trace(target)
	outcome := "ok"
	if r.Summary.HostNode != "" || r.Terminal != nil {
		trace.Cause = r.Summary.ID
		switch r.Summary.Status {
		case "failed", "blocked":
			outcome = "failed"
		case "review":
			outcome = "unknown"
		}
	}
	return s.Bus.Audit(ctx, tx, trace, action, outcome)
}

func (s *Service) perform(ctx context.Context, j work.Job, r run, i int) (api.OpsResult, error) {
	result := r.Results[i]
	// A recovered coordinator can only reconcile a dispatched operation.
	if result.Status == "inflight" {
		result.Status = "unknown"
		return result, nil
	}
	err := s.Bus.Admit(ctx, j, func(ctx context.Context, tx *sql.Tx) error {
		live, err := current(ctx, tx, j)
		if err != nil {
			return err
		}
		if !slices.Contains(live.Active, i) || live.Results[i] != result {
			return work.ErrLease
		}
		if live.Terminal != nil && live.Terminal.Stop[result.Node] {
			result.Status, result.Retryable, result.Exit = "stopped", false, -1
			return nil
		}
		if err = s.validate(ctx, tx, r.Frozen); err != nil {
			return access.ErrDenied
		}
		result.Status, result.Retryable, result.Exit = "inflight", false, -1
		result.Attempt++
		result.Output, result.Stderr, result.DurationMs = "", "", 0
		live.Results[i] = result
		if err = s.runAudit(ctx, tx, &r, "ops.dispatch", result.Node); err != nil {
			return err
		}
		return s.save(ctx, tx, &live)
	})
	if errors.Is(err, access.ErrDenied) {
		result.Status, result.Retryable = "blocked", false
		return result, nil
	}
	if err != nil {
		return result, err
	}
	if result.Status == "stopped" {
		return result, nil
	}
	guard := func(ctx context.Context, tx *sql.Tx) error {
		if err := s.Bus.CheckLease(ctx, tx, j); err != nil {
			return err
		}
		if r.Terminal != nil {
			live, err := current(ctx, tx, j)
			if err != nil || live.Terminal == nil || live.Terminal.Stop[result.Node] {
				return access.ErrDenied
			}
		}
		return s.validate(ctx, tx, r.Frozen)
	}
	started := time.Now()
	call, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	invocation := r.Frozen.call(i, r.Summary.ID)
	requested := false
	if r.Terminal != nil {
		invocation.Progress = func(stdout, stderr string) bool {
			if !requested {
				requested = !s.commandProgress(call, j, i, result.Node, stdout, stderr)
			}
			return !requested
		}
	}
	out, err := s.Invoke(call, invocation, guard)
	result.DurationMs = max(1, time.Since(started).Milliseconds())
	switch {
	case preflight.Code(err) != "":
		// No job bytes were sent. A transport error after the handshake
		// remains unknown and must be reconciled by a human.
		result.Status, result.Exit, result.Retryable = "blocked", -1, false
		if preflight.Code(err) == "executor_platform" {
			result.Stderr = "未找到适用于目标机系统和架构的运维执行器，请核对安装包。"
		} else {
			result.Stderr = "运维执行器校验或启动失败，请检查基础命令和临时目录执行权限。"
		}
	case err != nil || call.Err() != nil:
		result.Status = "unknown"
	case out.Status == "success" && (invocation.ReloadPath != "" && out.Before != invocation.Before || invocation.Definition.Kind == "write" && !writeReceipt(invocation.Definition, r.Frozen.Targets[i], out, false)):
		// A mismatched acknowledgement cannot prove whether the file changed.
		result.Status = "unknown"
	case out.Status == "blocked":
		result.Status = "blocked"
	case requested && out.Status == "stopped" && out.Exit == -1:
		result.Status = "stopped"
		result.Output, result.Stderr = domain.SafeOutput(out.Output), domain.SafeOutput(out.Stderr)
	case out.Status == "success" && out.Exit == 0 || out.Status == "failed" && out.Exit != 0 || out.Status == "timeout" && out.Exit == -1:
		result.Status, result.Exit = out.Status, out.Exit
		if kind := r.Frozen.Change.Definition.Kind; kind == "read" || kind == "write" {
			result.After, result.Changed = out.After, out.Changed
			result.Backup = kind == "write" && out.Status == "success" && out.Backup && out.Changed && r.Frozen.Change.Definition.RestoreRun == ""
		}
		result.Retryable = invocation.Definition.Kind != "write" && invocation.ReloadPath == "" && out.Status == "failed" && out.Exit == 75 && out.Retryable
		result.Output = domain.SafeOutput(out.Output)
		result.Stderr = domain.SafeOutput(out.Stderr)
		if out.DurationMs > 0 && out.DurationMs <= 12000 {
			result.DurationMs = out.DurationMs
		}
	default:
		result.Status = "unknown"
	}
	return result, nil
}

func (s *Service) execute(ctx context.Context, j work.Job) (work.Command, error) {
	var r run
	var stop bool
	err := s.Bus.Admit(ctx, j, func(ctx context.Context, tx *sql.Tx) error {
		var err error
		r, err = current(ctx, tx, j)
		if err != nil {
			return err
		}
		if r.Prepared {
			return nil
		}
		if err = s.validate(ctx, tx, r.Frozen); err != nil {
			r.Summary.Status = "blocked"
			stop = true
			if r.Summary.HostNode != "" || r.Terminal != nil {
				if err := s.runAudit(ctx, tx, &r, "ops.blocked", j.Target); err != nil {
					return err
				}
			}
			return s.save(ctx, tx, &r)
		}
		r.Prepared = true
		r.Active = next(&r)
		if len(r.Active) == 0 {
			if r.Terminal != nil && r.Summary.CommandStops > 0 && r.Summary.Pending == 0 {
				stop = true
				r.Summary.Status = terminal(r.Summary)
				if err = s.runAudit(ctx, tx, &r, "ops."+r.Summary.Status, j.Target); err != nil {
					return err
				}
				return s.save(ctx, tx, &r)
			}
			return work.ErrRejected
		}
		return s.save(ctx, tx, &r)
	})
	if err != nil || stop {
		return nil, err
	}
	group, gctx := errgroup.WithContext(ctx)
	group.SetLimit(domain.MaxConcurrent)
	for _, i := range r.Active {
		group.Go(func() error {
			v, err := s.perform(gctx, j, r, i)
			if err != nil {
				return err
			}
			return s.Bus.RecordResult(gctx, j, func(ctx context.Context, tx *sql.Tx, stopped bool) error {
				if stopped {
					return s.stoppedResult(ctx, tx, j, i, v)
				}
				live, err := current(ctx, tx, j)
				if err != nil {
					return err
				}
				if !slices.Contains(live.Active, i) {
					return work.ErrLease
				}
				live.Results[i] = v
				live.Active = slices.DeleteFunc(live.Active, func(n int) bool { return n == i })
				live.AfterBatch = v.Batch
				if v.Status != "success" && v.Status != "stopped" {
					live.Failures++
				}
				if err = s.event(ctx, tx, &live, v); err != nil {
					return err
				}
				return s.save(ctx, tx, &live)
			})
		})
	}
	if err := group.Wait(); err != nil {
		return nil, err
	}
	return func(ctx context.Context, tx *sql.Tx) error {
		if stopped, err := s.Bus.ReceiptOnly(ctx, tx, j); stopped {
			// Finish already holds the exact original lease. Its stopped
			// generation can only acknowledge the results saved above.
			return nil
		} else if err != nil {
			return err
		}
		live, err := current(ctx, tx, j)
		if err != nil {
			return err
		}
		if len(live.Active) > 0 {
			return work.ErrLease
		}
		domain.Count(&live.Summary, live.Results)
		if live.Summary.Unconfirmed == 0 && live.Failures < live.Frozen.Change.Definition.Threshold && len(next(&live)) > 0 {
			return s.enqueue(ctx, tx, &live)
		}
		live.Summary.Status = terminal(live.Summary)
		if err = s.save(ctx, tx, &live); err != nil {
			return err
		}
		return s.runAudit(ctx, tx, &live, "ops."+live.Summary.Status, j.Target)
	}, nil
}

package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/gitstore"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
	"time"
)

func (s *Service) Register(w *work.Worker) {
	s.registerProtection(w)
	w.Handlers[work.Route{Module: "delivery", Name: "deploy"}] = s.deployJob
	w.Handlers[work.Route{Module: "delivery", Name: "dispatch"}] = s.fire
	w.Handlers[work.Route{Module: "delivery", Name: "poll"}] = s.scheduled
	w.Timers = append(w.Timers, work.Schedule{ID: "delivery.poll", Spec: work.Spec{Module: "delivery", Kind: "poll", Recovery: work.Retry}, Every: 5 * time.Second, Due: func(ctx context.Context, tx *sql.Tx, now time.Time) (bool, error) {
		var exists int
		stopped, maskErr := s.Bus.ScheduleExclusions(ctx, tx)
		if maskErr != nil {
			return false, maskErr
		}
		err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM delivery_hooks WHERE instr(?, '|'||space_id||'|')=0 AND (next_at>0 AND next_at<=?))", stopped, now.UnixMilli()).Scan(&exists)
		return exists != 0, err
	}})
	s.registerExternalJobs(w)
}
func (s *Service) fire(ctx context.Context, j work.Job) (work.Command, error) {
	// Starting the graph and recording its ID are a single fenced local write.
	return func(ctx context.Context, tx *sql.Tx) error {
		var id, lock string
		var rev, at int64
		err := tx.QueryRowContext(ctx, "SELECT hook_id,revision,lock_id,at FROM delivery_receipts WHERE tracking=? AND space_id=? AND job=? AND result='queued'", j.Target, j.Space, j.ID).Scan(&id, &rev, &lock, &at)
		if err != nil {
			return work.ErrRejected
		}
		h, err := loadHook(ctx, tx, id)
		if err != nil {
			return err
		}
		a := h.Sources.Actor
		result, run := "inactive", ""
		if rev == h.Config.Revision && a.Space == j.Space && a.Member == j.Subject && a.Principal == j.Actor && s.ready(ctx, tx, h) == nil {
			signal := h.signal(j.Target, lock, at)
			out, err := s.Graph.Webhook(ctx, tx, signal)
			if err != nil {
				return err
			}
			result, run = out.Reason, out.RunID
		}
		_, err = tx.ExecContext(ctx, "UPDATE delivery_receipts SET result=?,run_id=? WHERE tracking=? AND space_id=?", result, run, j.Target, j.Space)
		if err != nil {
			return err
		}
		if run == "" {
			return s.Bus.Audit(ctx, tx, j.Trace, "delivery.trigger", "denied")
		}
		return s.Bus.Audit(ctx, tx, j.Trace, "delivery.trigger", "ok")
	}, nil
}

func (s *Service) inspectPoll(ctx context.Context, tx *sql.Tx, a access.Subject, in api.RepoHookRef) (hook, error) {
	h, err := loadHook(ctx, tx, in.ID)
	if err != nil {
		return h, err
	}
	if h.Sources.Actor != a || h.Config.Method != "poll" {
		return h, access.ErrDenied
	}
	if h.Config.Revision != in.Revision {
		return h, access.ErrConflict
	}
	return h, s.ready(ctx, tx, h)
}

func (s *Service) Poll(ctx context.Context, in api.RepoHookRef) (api.RepoReceipt, error) {
	var h hook
	err := s.Run(ctx, "delivery.poll", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		h, err = s.inspectPoll(ctx, tx, a, in)
		if err != nil {
			return err
		}
		// A manual poll may admit a graph run. Spend the ticket for this exact
		// binding and baseline before fetching, then recheck both before admission.
		return s.ConsumeImpact(ctx, tx, in.Token, "delivery.poll", h)
	})
	if err != nil {
		return api.RepoReceipt{}, err
	}
	return s.poll(ctx, h, nil)
}
func (s *Service) poll(ctx context.Context, h hook, job *work.Job) (api.RepoReceipt, error) {
	b, err := s.collect(ctx, h.Sources, nil)
	if err != nil {
		return api.RepoReceipt{}, err
	}
	v := api.RepoReceipt{Tracking: rand.Text(), Delivery: "poll." + rand.Text(), Alias: h.Config.Alias, Method: "poll", At: s.Bus.Now().UnixMilli(), Commit: pin(b, h.Config.Alias)}
	if v.Commit == "" {
		_ = b.key().Remove(s.Bus.DB)
		return api.RepoReceipt{}, access.ErrConflict
	}
	err = s.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if job != nil {
			if err := s.Bus.CheckLease(ctx, tx, *job); err != nil {
				return err
			}
		} else {
			if err := s.Demand(ctx, tx, "delivery.trigger", projects.Scope(h.Config.ProjectID)); err != nil {
				return err
			}
		}
		if err := s.liveHook(ctx, tx, h); err != nil {
			return err
		}
		current, err := loadHook(ctx, tx, h.Config.ID)
		if err != nil {
			return err
		}
		if current.Last == v.Commit {
			v.Decision = "unchanged"
			return nil
		}
		if current.Last != h.Last {
			return access.ErrConflict
		}
		if _, err = tx.ExecContext(ctx, "UPDATE delivery_hooks SET last_sha=? WHERE id=?", v.Commit, h.Config.ID); err != nil {
			return err
		}
		if current.Last == "" && !h.Config.BuildOnFirstObservation {
			v.Decision = "baseline"
			return s.Audit(ctx, tx, h.Sources.Actor, "delivery.baseline", h.Config.ID)
		}
		v, err = s.queue(ctx, tx, h, b, v, gitstore.Digest([]byte(v.Delivery+v.Commit)))
		return err
	})
	if err != nil || v.LockID != b.Meta.ID {
		_ = b.key().Remove(s.Bus.DB)
	}
	if err != nil {
		return api.RepoReceipt{}, err
	}
	return v, nil
}
func (s *Service) scheduled(ctx context.Context, j work.Job) (work.Command, error) {
	var h hook
	var due bool
	err := s.Bus.Admit(ctx, j, func(ctx context.Context, tx *sql.Tx) error {
		var id string
		stopped, maskErr := s.Bus.ScheduleExclusions(ctx, tx)
		if maskErr != nil {
			return maskErr
		}
		err := tx.QueryRowContext(ctx, "SELECT id FROM delivery_hooks WHERE instr(?, '|'||space_id||'|')=0 AND (next_at>0 AND next_at<=?) ORDER BY next_at,id LIMIT 1", stopped, s.Bus.Now().UnixMilli()).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		h, err = loadHook(ctx, tx, id)
		if err != nil {
			return err
		}
		next := s.Bus.Now().Add(time.Duration(h.Config.Seconds) * time.Second).UnixMilli()
		if _, err = tx.ExecContext(ctx, "UPDATE delivery_hooks SET next_at=? WHERE id=?", next, id); err != nil {
			return err
		}
		due = s.ready(ctx, tx, h) == nil
		if !due {
			return s.Audit(ctx, tx, h.Sources.Actor, "delivery.poll_blocked", id)
		}
		return nil
	})
	if err != nil || !due {
		return nil, err
	}
	if _, err = s.poll(ctx, h, &j); err != nil {
		return func(ctx context.Context, tx *sql.Tx) error {
			return s.Bus.Audit(ctx, tx, h.Sources.Actor.Trace(h.Config.ID), "delivery.poll", "failed")
		}, nil
	}
	return nil, nil
}

package app

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

type result struct{ waiting, good, bad, unknown bool }

func unresolved(state string) bool {
	switch state {
	case "queued", "sent", "received", "running", "pending", "computing", "ready":
		return true
	}
	return false
}

func (v *result) include(state, reason string) {
	if unresolved(state) {
		v.waiting = true
		return
	}
	switch state {
	case "success", "succeeded":
		v.good = true
	case "partial":
		v.good, v.bad = true, true
	case "unknown":
		v.unknown = true
	case "skipped":
		if reason != "branch" {
			v.bad = true
		}
	default:
		v.bad = true
	}
}
func (v result) status() string {
	switch {
	case v.waiting:
		return "running"
	case v.unknown:
		return "unknown"
	case v.good && v.bad:
		return "partial"
	case v.bad:
		return "failed"
	default:
		return "success"
	}
}

func (r *invocation) summarize() {
	for i := len(r.Steps) - 1; i >= 0; i-- {
		c := &r.View.Calls[i]
		if c.State != "running" {
			continue
		}
		var res result
		for _, t := range c.Targets {
			res.include(t.State, t.Reason)
		}
		for j := i + 1; j < len(r.Steps); j++ {
			if r.Steps[j].Parent == i {
				child := r.View.Calls[j]
				res.include(child.State, child.Reason)
			}
		}
		if c.Reason == "output" {
			res.bad = true
		}
		c.State = res.status()
		if c.State == "failed" && c.Reason == "" {
			c.Reason = "target"
		}
	}
}

func (s *Service) finish(ctx context.Context, tx *sql.Tx, r *invocation) error {
	r.summarize()
	now := s.Bus.Now().UnixMilli()
	v := &r.View
	v.State = v.Calls[0].State
	if v.State != "running" {
		v.FinishedAt = now
		if v.Reason == "" {
			v.Reason = v.Calls[0].Reason
		}
		outcome := "ok"
		if v.State == "unknown" {
			outcome = "unknown"
		} else if v.State != "success" {
			outcome = "failed"
		}
		if err := s.Bus.Audit(ctx, tx, r.trace(v.ID), "scenes."+v.State, outcome); err != nil {
			return err
		}
	}
	return save(ctx, tx, r, now+1000)
}

func (s *Service) stop(ctx context.Context, tx *sql.Tx, r *invocation, why string) error {
	r.View.Reason = why
	for i := range r.View.Calls {
		c := &r.View.Calls[i]
		if c.State == "pending" || c.State == "ready" || c.State == "computing" {
			c.State = "failed"
		}
		if c.State == "failed" || c.State == "running" {
			c.Reason = why
		}
		r.Steps[i].Inputs = ""
		for j := range c.Targets {
			t := &c.Targets[j]
			if t.State == "pending" {
				t.State, t.Reason = "skipped", why
			}
		}
	}
	if err := s.receipts(ctx, tx, r, true); err != nil {
		return err
	}
	return s.finish(ctx, tx, r)
}

// Restore the complete pre-release snapshot on an expected rejection. The
// worker may record a terminal outcome but never commit a partial enqueue.
func (s *Service) resume(ctx context.Context, tx *sql.Tx, r *invocation, live []bound) error {
	if _, err := tx.ExecContext(ctx, "SAVEPOINT scene_resume"); err != nil {
		return err
	}
	err := s.advance(ctx, tx, r, live)
	if err != nil {
		if !expected(err) {
			return err
		}
		if _, e := tx.ExecContext(ctx, "ROLLBACK TO scene_resume"); e != nil {
			return e
		}
	}
	if _, e := tx.ExecContext(ctx, "RELEASE scene_resume"); e != nil {
		return e
	}
	if err == nil {
		return nil
	}
	old, e := loadRun(ctx, tx, r.Space, r.View.ID)
	if e != nil {
		return e
	}
	why := "failed"
	if errors.Is(err, access.ErrDenied) || errors.Is(err, work.ErrUnavailable) {
		why = "revoked"
	}
	return s.stop(ctx, tx, &old, why)
}

func (s *Service) progress(ctx context.Context, tx *sql.Tx, r *invocation) error {
	if r.View.Reason != "" {
		return s.stop(ctx, tx, r, r.View.Reason)
	}
	sending := r.View.Calls[0].State == "running"
	if sending {
		if err := s.receipts(ctx, tx, r, false); err != nil {
			return err
		}
		queued := false
		for _, c := range r.View.Calls {
			for _, t := range c.Targets {
				if t.State == "queued" {
					queued = true
				}
			}
		}
		if !queued {
			return s.finish(ctx, tx, r)
		}
	}
	live := make([]bound, len(r.Steps))
	for i, c := range r.View.Calls {
		if c.State == "skipped" {
			continue
		}
		if c.Deadline <= s.Bus.Now().UnixMilli() {
			return s.stop(ctx, tx, r, "timeout")
		}
		b, err := s.checked(ctx, tx, r, i)
		if expected(err) {
			return s.stop(ctx, tx, r, "revoked")
		}
		if err != nil {
			return err
		}
		live[i] = b
	}
	if sending {
		return s.finish(ctx, tx, r)
	}
	return s.resume(ctx, tx, r, live)
}

func (s *Service) Tick(ctx context.Context, tx *sql.Tx) error {
	if err := s.Bus.Require(ctx, tx, "scenes"); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, "SELECT body FROM scene_invocations WHERE state='running' AND due_at<=? ORDER BY due_at,seq LIMIT 4", s.Bus.Now().UnixMilli())
	if err != nil {
		return err
	}
	var due []invocation
	if err = each(rows, func(r invocation) { due = append(due, r) }); err != nil {
		return err
	}
	for i := range due {
		if err := s.progress(ctx, tx, &due[i]); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) Register(w *work.Worker) {
	w.Handlers[work.Route{Module: "scenes", Name: "advance"}] = func(context.Context, work.Job) (work.Command, error) { return s.Tick, nil }
	w.Timers = append(w.Timers, work.Schedule{ID: "scenes.calls", Every: time.Second, Spec: work.Spec{Module: "scenes", Kind: "advance", Recovery: work.Retry},
		Due: func(ctx context.Context, tx *sql.Tx, now time.Time) (bool, error) {
			var due bool
			err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM scene_invocations WHERE state='running' AND due_at<=?)", now.UnixMilli()).Scan(&due)
			return due, err
		}})
}

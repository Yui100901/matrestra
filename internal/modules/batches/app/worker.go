package app

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/actions/contract"
	"github.com/Yui100901/matrestra/internal/modules/batches/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/store"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func (s *Service) retry(ctx context.Context, tx *sql.Tx, h *header, e *entry) error {
	v := &e.Item
	v.Retryable = false
	if !e.Submitted || v.State != "failed" || !v.RetrySafe {
		return nil
	}
	err := tx.QueryRowContext(ctx, `SELECT run_id FROM batch_retries WHERE prior_id=?`, v.OperationID).Scan(&v.RetriedBy)
	if err == nil {
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	v.Retryable, err = s.Actions.Retryable(ctx, tx, h.Actor.Space, v.OperationID, h.origin())
	return err
}

func project(e *entry, d api.DeviceAction) {
	v := &e.Item
	v.State, v.Reason, v.Deadline, v.Attempts = d.State, d.Reason, d.Deadline, int64(d.Attempts)
	v.SentAt, v.ReceivedAt, v.FinishedAt = d.SentAt, d.ReceivedAt, d.FinishedAt
	v.Confirmation, v.ConfirmedAt, v.ReadingID = d.Confirmation, d.ConfirmedAt, d.ReadingID
	v.LateOutcome, v.LateAt, v.Finding = d.LateOutcome, d.LateAt, d.Finding
	if v.State == "blocked" || v.State == "cancelled" {
		v.State = "skipped"
	}
}

func (s *Service) record(ctx context.Context, tx *sql.Tx, h *header, e entry, before api.BatchItem) error {
	v := e.Item
	if v == before {
		return nil
	}
	if err := saveItem(ctx, tx, e); err != nil {
		return err
	}
	if before.State == v.State {
		return nil
	}
	outcome := "ok"
	switch v.State {
	case "failed", "unknown":
		outcome = v.State
	case "skipped":
		outcome = "denied"
	}
	return s.Bus.Audit(ctx, tx, h.trace(v.OperationID), "batches.target."+v.State, outcome)
}

func (s *Service) sync(ctx context.Context, tx *sql.Tx, r *run) error {
	h := &r.Header
	for i := range r.Entries {
		e := &r.Entries[i]
		v := &e.Item
		before := *v
		if h.Summary.State == "stopping" {
			if v.State == "waiting" {
				v.State, v.Reason, v.FinishedAt = "skipped", h.Summary.Reason, s.Bus.Now().UnixMilli()
			}
			if e.Submitted && v.State == "queued" {
				if err := s.Actions.Withdraw(ctx, tx, h.Actor.Space, v.OperationID, h.origin()); err != nil {
					return err
				}
			}
		}
		if e.Submitted {
			d, err := s.Actions.Status(ctx, tx, h.Actor.Space, v.OperationID, h.origin())
			if err != nil {
				return err
			}
			project(e, d)
			if err := s.retry(ctx, tx, h, e); err != nil {
				return err
			}
		}
		if err := s.record(ctx, tx, h, *e, before); err != nil {
			return err
		}
	}
	return nil
}

// Keep large waves within the writer deadline. The entire wave and all
// operation IDs were reserved at acceptance. Only the worker can refill
// this wave, and a read cannot move its boundary or enqueue a command.
const releaseLimit = 32

func pendingWave(r *run) bool {
	for _, e := range r.Entries {
		if e.Item.State == "waiting" && e.Item.Wave == r.Header.Summary.CurrentWave {
			return true
		}
	}
	return false
}

func (s *Service) release(ctx context.Context, tx *sql.Tx, r *run, start bool) error {
	h := &r.Header
	now := s.Bus.Now().UnixMilli()
	if start {
		h.Summary.CurrentWave++
		h.Summary.Revision++
		if err := saveHeader(ctx, tx, r, now, now); err != nil {
			return err
		}
	}
	// Only admission within this wave shares reads. The worker and the
	// transport each start fresh in their next transaction, even for retries.
	ctx = s.WithGrantReads(store.WithStatements(ctx, tx), tx)
	remaining := releaseLimit
	for i := range r.Entries {
		e := &r.Entries[i]
		v := &e.Item
		if v.State != "waiting" || v.Wave != h.Summary.CurrentWave {
			continue
		}
		if remaining == 0 {
			break
		}
		remaining--
		if e.Plan == nil {
			return access.ErrConflict
		}
		before := *v
		// A later manual command can supersede a failure while this wave waits.
		if v.RetryOf != "" {
			ok, err := s.Actions.Retryable(ctx, tx, h.Actor.Space, v.RetryOf, contract.Origin{Source: "group", Parent: h.Summary.RetryOf})
			if err != nil {
				return err
			}
			if !ok {
				v.State, v.Reason, v.FinishedAt = "skipped", "changed", now
				if err := s.record(ctx, tx, h, *e, before); err != nil {
					return err
				}
				continue
			}
		}
		d, err := s.Actions.SubmitReserved(ctx, tx, *e.Plan, h.origin(), v.OperationID, v.OperationID)
		if why := reason(err); why != "" {
			v.State, v.Reason, v.FinishedAt = "skipped", why, now
		} else if err != nil {
			return err
		} else {
			e.Submitted = true
			project(e, d)
		}
		if err := s.record(ctx, tx, h, *e, before); err != nil {
			return err
		}
	}
	if start {
		return s.Bus.Audit(ctx, tx, h.trace(h.Summary.GroupID), "batches.release", "ok")
	}
	return nil
}

func failures(r *run) int64 {
	var n int64
	for _, e := range r.Entries {
		if e.Plan != nil && (e.Item.State == "failed" || e.Item.State == "unknown" || e.Item.State == "skipped") {
			n++
		}
	}
	return n
}

func (s *Service) progress(ctx context.Context, tx *sql.Tx, r *run, release bool) error {
	h := &r.Header
	v := &h.Summary
	now := s.Bus.Now()
	if v.State != "finished" && v.State != "stopping" {
		if err := s.authorized(ctx, tx, h); reason(err) != "" {
			v.State, v.Reason = "stopping", "revoked"
			v.Revision++
		} else if err != nil {
			return err
		}
	}
	if err := s.sync(ctx, tx, r); err != nil {
		return err
	}
	if v.State == "finished" {
		if r.view().Summary.Counts != v.Counts {
			return saveHeader(ctx, tx, r, 0, now.UnixMilli())
		}
		return nil
	}
	counts := r.view().Summary.Counts
	if pendingWave(r) {
		if release && (v.State == "running" || v.State == "draining") {
			if err := s.release(ctx, tx, r, false); err != nil {
				return err
			}
		}
	} else if counts.InFlight == 0 {
		switch {
		case counts.Waiting == 0:
			if v.State != "stopping" {
				v.Reason = domain.Outcome(counts)
			}
			v.State, v.FinishedAt = "finished", now.UnixMilli()
			v.Revision++
			if err := s.Bus.Audit(ctx, tx, h.trace(v.GroupID), "batches.finished."+v.Reason, "ok"); err != nil {
				return err
			}
		case v.State == "paused":
		case v.State == "draining" || failures(r)-h.Acknowledged >= h.Intent.FailureLimit || h.Intent.PauseBetween && v.CurrentWave > 0 && v.Reason != "continue":
			switch {
			case v.State == "draining":
				v.Reason = "manual"
			case failures(r)-h.Acknowledged >= h.Intent.FailureLimit:
				v.Reason = "threshold"
			default:
				v.Reason = "between"
			}
			v.State = "paused"
			v.Revision++
			if err := s.Bus.Audit(ctx, tx, h.trace(v.GroupID), "batches.pause."+v.Reason, "ok"); err != nil {
				return err
			}
		case release && v.State == "running":
			v.Reason = ""
			if err := s.release(ctx, tx, r, true); err != nil {
				return err
			}
		}
	}
	due := now.UnixMilli()
	if release {
		due = now.Add(time.Second).UnixMilli()
	}
	return saveHeader(ctx, tx, r, due, now.UnixMilli())
}

func (s *Service) Tick(ctx context.Context, tx *sql.Tx) error {
	if err := s.Bus.Require(ctx, tx, "batches"); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, "SELECT space_id,id FROM batch_runs WHERE state IN ('running','draining','stopping') AND due_at<=? ORDER BY due_at,id LIMIT 2", s.Bus.Now().UnixMilli())
	if err != nil {
		return err
	}
	var ids [][2]string
	for rows.Next() {
		var pair [2]string
		if err := rows.Scan(&pair[0], &pair[1]); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, pair)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, pair := range ids {
		r, err := s.load(ctx, tx, pair[0], pair[1])
		if err != nil {
			return err
		}
		if err = s.progress(ctx, tx, &r, true); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) Register(w *work.Worker) {
	w.Handlers[work.Route{Module: "batches", Name: "advance"}] = func(context.Context, work.Job) (work.Command, error) { return s.Tick, nil }
	w.Timers = append(w.Timers, work.Schedule{ID: "batches.waves", Every: time.Second, Spec: work.Spec{Module: "batches", Kind: "advance", Recovery: work.Retry},
		Due: func(ctx context.Context, tx *sql.Tx, now time.Time) (bool, error) {
			var due bool
			err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM batch_runs WHERE state IN ('running','draining','stopping') AND due_at<=?)", now.UnixMilli()).Scan(&due)
			return due, err
		}})
}

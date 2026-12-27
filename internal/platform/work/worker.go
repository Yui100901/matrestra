package work

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"sync"
	"time"
)

type Route struct{ Module, Name string }

// Handler performs external work outside the writer and returns only a local
// mutation. It must honor cancellation, reauthorize the principal before any
// effect, and use a stable operation ID at the destination.
type Handler func(context.Context, Job) (Command, error)

type Schedule struct {
	ID    string
	Spec  Spec
	Every time.Duration
	// EnabledOnly skips even registering a clock until the module is online.
	EnabledOnly bool
	// Due avoids consuming queue capacity when a module has no eligible work.
	Due func(context.Context, *sql.Tx, time.Time) (bool, error)
}

type Worker struct {
	Bus         *Bus
	Holder      string
	Lease, Poll time.Duration
	Handlers    map[Route]Handler
	Consumers   map[Route]Consumer
	Timers      []Schedule
	OnError     func(error)
	AfterCycle  func(context.Context) error
	Parallelism int
}

func NewWorker(b *Bus) *Worker {
	return &Worker{Bus: b, Holder: rand.Text(), Lease: 30 * time.Second, Poll: 250 * time.Millisecond,
		Handlers: map[Route]Handler{}, Consumers: map[Route]Consumer{}}
}

// RemoveSchedule drops a module clock on suspension. Job receipts remain
// available for reconciliation and a subsequent enable starts a fresh interval.
func RemoveSchedule(ctx context.Context, tx *sql.Tx, module, id string) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM schedules WHERE module=? AND id=?", module, id)
	return err
}

// Tick coalesces missed intervals. A disabled module advances its clock
// without enqueuing any catch-up work.
func (b *Bus) Tick(ctx context.Context, s Schedule) error {
	if !valid(s.ID, s.Spec.Module, s.Spec.Kind) || s.Every < time.Millisecond {
		return ErrInvalid
	}
	if s.EnabledOnly {
		var enabled bool
		if err := b.DB.Read().QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM module_states WHERE module=? AND state='enabled')", s.Spec.Module).Scan(&enabled); err != nil || !enabled {
			return err
		}
	}
	now := b.Now()
	var deadline, interval int64
	err := b.DB.Read().QueryRowContext(ctx, "SELECT next_at,interval_ms FROM schedules WHERE id=?", s.ID).Scan(&deadline, &interval)
	if err == nil && deadline > now.UnixMilli() && s.Every.Milliseconds() == interval {
		return nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	return b.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if err := b.running(ctx, tx); err != nil {
			return err
		}
		if s.EnabledOnly {
			if err := b.gate(ctx, tx, s.Spec.Module); errors.Is(err, ErrUnavailable) {
				return nil
			} else if err != nil {
				return err
			}
		}
		now := b.Now()
		next := now.Add(s.Every).UnixMilli()
		err := tx.QueryRowContext(ctx, "SELECT next_at,interval_ms FROM schedules WHERE id=? AND module=? AND kind=?", s.ID, s.Spec.Module, s.Spec.Kind).Scan(&deadline, &interval)
		if errors.Is(err, sql.ErrNoRows) {
			_, err = tx.ExecContext(ctx, "INSERT INTO schedules(id,module,kind,interval_ms,next_at) VALUES(?,?,?,?,?)", s.ID, s.Spec.Module, s.Spec.Kind, s.Every.Milliseconds(), next)
			return err
		}
		if err != nil {
			return err
		}
		if interval == s.Every.Milliseconds() {
			if deadline > now.UnixMilli() {
				return nil
			}
			due := true
			if s.Due != nil {
				if err = b.gate(ctx, tx, s.Spec.Module); errors.Is(err, ErrUnavailable) {
					due = false
				} else if err != nil {
					return err
				} else {
					due, err = s.Due(ctx, tx, now)
					if err != nil {
						return err
					}
				}
			}
			if due {
				_, err := b.Enqueue(ctx, tx, Trace{"platform", "scheduler", "scheduler", s.ID, rand.Text()}, s.Spec, now)
				if err != nil && !errors.Is(err, ErrUnavailable) {
					return err
				}
			}
		}
		_, err = tx.ExecContext(ctx, "UPDATE schedules SET next_at=?,interval_ms=? WHERE id=?", next, s.Every.Milliseconds(), s.ID)
		return err
	})
}

func (w *Worker) execute(ctx context.Context, j Job) error {
	handler := w.Handlers[Route{j.Module, j.Kind}]
	if handler == nil {
		return errors.Join(ErrUnavailable, w.Bus.Fail(ctx, j))
	}
	active, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		tick := time.NewTicker(w.Lease / 3)
		defer tick.Stop()
		for {
			select {
			case <-stop:
				done <- nil
				return
			case <-active.Done():
				done <- active.Err()
				return
			case <-tick.C:
				if err := w.Bus.Renew(active, j, w.Lease); err != nil {
					cancel()
					done <- err
					return
				}
			}
		}
	}()
	commit, err := handler(active, j)
	close(stop)
	if leaseErr := <-done; leaseErr != nil {
		return leaseErr
	}
	if err != nil {
		return errors.Join(err, w.Bus.Fail(ctx, j))
	}
	return w.Bus.Finish(ctx, j, commit)
}

// CycleError identifies a failed phase without exposing a command, SQL,
// job target or event payload. Unwrap preserves cancellation and lease checks.
type CycleError struct {
	phase string
	cause error
}

func (e *CycleError) Error() string { return "worker " + e.phase + " failed" }
func (e *CycleError) Phase() string { return e.phase }
func (e *CycleError) Unwrap() error { return e.cause }

func (w *Worker) report(phase string, err error) {
	if err != nil && w.OnError != nil && !errors.Is(err, context.Canceled) {
		w.OnError(&CycleError{phase, err})
	}
}

// A negative hint can delay newly committed work until the next poll.
// The writer always rechecks availability, permissions and the lease.
func (w *Worker) pending(ctx context.Context, phase, query string, args ...any) bool {
	var ready bool
	if err := w.Bus.DB.Read().QueryRowContext(ctx, query, args...).Scan(&ready); err != nil {
		w.report(phase, err)
		return false
	}
	return ready
}

// Cycle admits at most one queued job and one message per consumer. A lost
// receipt is fenced by the durable lease, even if cancellation is delayed.
func (w *Worker) Cycle(ctx context.Context) {
	for _, s := range w.Timers {
		w.report("schedule", w.Bus.Tick(ctx, s))
	}
	for r, f := range w.Consumers {
		if !w.pending(ctx, "poll_events", `SELECT EXISTS(SELECT 1 FROM outbox WHERE consumer=? AND module=? AND state='pending' AND available_at<=?)`, r.Name, r.Module, w.Bus.Now().UnixMilli()) {
			continue
		}
		_, err := w.Bus.Deliver(ctx, r.Module, r.Name, f)
		if !errors.Is(err, ErrUnavailable) {
			w.report("deliver", err)
		}
	}
	w.one(ctx)
	if w.AfterCycle != nil {
		w.report("maintenance", w.AfterCycle(ctx))
	}
}

func (w *Worker) one(ctx context.Context) {
	now := w.Bus.Now().UnixMilli()
	if !w.pending(ctx, "poll_jobs", `SELECT EXISTS(SELECT 1 FROM jobs WHERE state='leased' AND lease_until<=?)
 OR EXISTS(SELECT 1 FROM jobs WHERE state='queued' AND due_at<=? AND NOT EXISTS
 (SELECT 1 FROM module_states s WHERE s.module=jobs.module AND s.state!='enabled'))`, now, now) {
		return
	}
	j, err := w.Bus.Claim(ctx, w.Holder, w.Lease)
	if err == nil {
		w.report("execute", w.execute(ctx, j))
	} else if !errors.Is(err, sql.ErrNoRows) {
		w.report("claim", err)
	}
}

func (w *Worker) Run(ctx context.Context) {
	// There is only one scheduler and consumer loop. Additional slots
	// claim jobs only and never start without a lease of their own.
	var slots sync.WaitGroup
	for i := 1; i < min(16, w.Parallelism); i++ {
		slots.Go(func() { w.loop(ctx, w.one) })
	}
	w.loop(ctx, w.Cycle)
	slots.Wait()
}

func (w *Worker) loop(ctx context.Context, cycle func(context.Context)) {
	ticker := time.NewTicker(w.Poll)
	defer ticker.Stop()
	for ctx.Err() == nil {
		cycle(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

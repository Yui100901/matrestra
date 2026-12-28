package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/actions/contract"
	"github.com/Yui100901/matrestra/internal/platform/work"
	"github.com/Yui100901/matrestra/protocol/device"
)

// Open establishes an authenticated transport only. It has no access to the
// payload. Once Send has been called a transport error is always ambiguous.
type Gateway = contract.Gateway
type Connection = contract.Connection

func (s *Service) pushJob(ctx context.Context, tx *sql.Tx, o operation, at time.Time) (string, error) {
	return s.Bus.Enqueue(ctx, tx, o.trace(), work.Spec{Module: "actions", Kind: "push", Recovery: work.Retry}, at)
}

func (s *Service) pending(ctx context.Context, tx *sql.Tx, job work.Job) (*operation, error) {
	var id string
	err := tx.QueryRowContext(ctx, `SELECT operation_id FROM action_dispatch WHERE operation_id=? AND job_id=? AND space_id=? AND mode='push'`,
		job.Cause, job.ID, job.Space).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	o, err := s.lookup(ctx, tx, job.Space, id)
	if err != nil || o.View.State != "queued" {
		return nil, err
	}
	return &o, nil
}

func (s *Service) notSent(job work.Job) work.Command {
	return func(ctx context.Context, tx *sql.Tx) error {
		o, err := s.pending(ctx, tx, job)
		if err != nil || o == nil {
			return err
		}
		n, attempt, now := o.View.Attempts+1, rand.Text(), s.Bus.Now()
		if _, err = tx.ExecContext(ctx, `INSERT INTO action_attempts(id,operation_id,number,at,outcome) VALUES(?,?,?,?,'unsent')`,
			attempt, o.OperationID, n, now.UnixMilli()); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "UPDATE action_targets SET attempts=?,attempt=?,reason='unsent' WHERE operation_id=?", n, attempt, o.OperationID); err != nil {
			return err
		}
		if err = s.Bus.Audit(ctx, tx, o.trace(), "actions.connect.unsent", "failed"); err != nil {
			return err
		}
		due := now.Add(time.Duration(n) * time.Second)
		if n >= 3 || due.UnixMilli() >= o.View.Deadline {
			return s.stop(ctx, tx, *o, "blocked", "unsent")
		}
		next, err := s.pushJob(ctx, tx, *o, due)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE action_dispatch SET job_id=?,due_at=? WHERE operation_id=?", next, due.UnixMilli(), o.OperationID)
		return err
	}
}

func (s *Service) push(ctx context.Context, job work.Job) (work.Command, error) {
	// Check before opening the pinned gateway, then again immediately before
	// persisting the send intent. Both transactions require the live lease.
	var endpoint *api.NodeEndpoint
	var transport Gateway
	err := s.Bus.Admit(ctx, job, func(ctx context.Context, tx *sql.Tx) error {
		o, err := s.pending(ctx, tx, job)
		if err != nil || o == nil {
			return err
		}
		if err = s.authorizeDispatch(ctx, tx, *o); err != nil {
			if reason := decision(err); reason != "" {
				return s.stop(ctx, tx, *o, "blocked", reason)
			}
			return err
		}
		endpoint = o.Plan.Endpoint
		if endpoint == nil {
			return nil
		}
		var revision int64
		transport, revision, err = s.route(ctx, tx, job.Space, *endpoint, true)
		if err != nil && !errors.Is(err, ErrRoute) {
			return err
		}
		if transport == nil || revision != o.Plan.GatewayRevision {
			endpoint = nil
			return s.stop(ctx, tx, *o, "blocked", "route")
		}
		return nil
	})
	if err != nil || endpoint == nil {
		return nil, err
	}
	conn, err := transport.Open(ctx, *endpoint)
	if err != nil {
		return s.notSent(job), nil
	}
	defer conn.Close()
	var command *device.Command
	err = s.Bus.Admit(ctx, job, func(ctx context.Context, tx *sql.Tx) error {
		o, err := s.pending(ctx, tx, job)
		if err != nil || o == nil {
			return err
		}
		command, err = s.issue(ctx, tx, *o)
		return err
	})
	if err != nil || command == nil {
		return nil, err
	}
	sent := conn.Send(ctx, *command)
	return func(ctx context.Context, tx *sql.Tx) error {
		o, err := s.lookup(ctx, tx, job.Space, job.Cause)
		if err != nil || o.View.State != "sent" || o.View.Attempt != command.Attempt {
			return err
		}
		if !sent {
			if _, err := tx.ExecContext(ctx, "UPDATE action_targets SET reason='transport' WHERE operation_id=?", job.Cause); err != nil {
				return err
			}
			return s.Bus.Audit(ctx, tx, o.trace(), "actions.gateway", "unknown")
		}
		if _, err := tx.ExecContext(ctx, "UPDATE action_targets SET state='received',received_at=?,reason='' WHERE operation_id=?", s.Bus.Now().UnixMilli(), job.Cause); err != nil {
			return err
		}
		return s.Bus.Audit(ctx, tx, o.trace(), "actions.gateway.received", "ok")
	}, nil
}

func (s *Service) sweep(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `SELECT space_id,operation_id FROM action_targets WHERE state IN ('queued','sent','received') AND deadline<=? ORDER BY deadline,operation_id LIMIT 64`, s.Bus.Now().UnixMilli())
	if err != nil {
		return err
	}
	var due [][2]string
	for rows.Next() {
		var item [2]string
		if err := rows.Scan(&item[0], &item[1]); err != nil {
			rows.Close()
			return err
		}
		due = append(due, item)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, pair := range due {
		if _, err := s.lookup(ctx, tx, pair[0], pair[1]); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) Register(w *work.Worker) {
	w.Handlers[work.Route{Module: "actions", Name: "push"}] = s.push
	w.Handlers[work.Route{Module: "actions", Name: "expire"}] = func(context.Context, work.Job) (work.Command, error) { return s.sweep, nil }
	w.Timers = append(w.Timers, work.Schedule{ID: "actions.deadlines", Every: time.Second,
		Spec: work.Spec{Module: "actions", Kind: "expire", Recovery: work.Retry},
		Due: func(ctx context.Context, tx *sql.Tx, now time.Time) (bool, error) {
			var due bool
			err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM action_targets WHERE state IN ('queued','sent','received') AND deadline<=?)`, now.UnixMilli()).Scan(&due)
			return due, err
		}})
}

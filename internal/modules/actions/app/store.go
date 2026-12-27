package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/actions/contract"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/store"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

type operation struct {
	contract.Dispatch
	View api.DeviceAction
}

func (o operation) trace() work.Trace {
	t := o.Plan.Actor.Trace(o.Plan.View.Intent.NodeID)
	t.Cause = o.OperationID
	return t
}

func read(ctx context.Context, tx *sql.Tx, space, id string) (operation, error) {
	var o operation
	var raw []byte
	v := &o.View
	err := tx.QueryRowContext(ctx, `SELECT a.seq,a.id,a.plan,a.member_id,a.source,a.parent,a.accepted_at,a.deadline,
 t.state,t.reason,t.attempt,t.attempts,t.sent_at,t.received_at,t.finished_at,t.outputs_json,t.confirmation,t.confirmed_at,t.reading_id,
 t.late_outcome,t.late_at,t.checked_by,t.checked_at,t.finding
 FROM action_operations a JOIN action_targets t ON t.operation_id=a.id AND t.space_id=a.space_id
 WHERE a.space_id=? AND a.id=?`, space, id).Scan(&v.Cursor, &v.ID, &raw, &v.Actor, &v.Source, &v.Parent, &v.AcceptedAt, &v.Deadline,
		&v.State, &v.Reason, &v.Attempt, &v.Attempts, &v.SentAt, &v.ReceivedAt, &v.FinishedAt, &v.OutputsJSON, &v.Confirmation, &v.ConfirmedAt, &v.ReadingID,
		&v.LateOutcome, &v.LateAt, &v.CheckedBy, &v.CheckedAt, &v.Finding)
	if errors.Is(err, sql.ErrNoRows) {
		return o, access.ErrDenied
	}
	if err != nil {
		return o, err
	}
	if err = json.Unmarshal(raw, &o.Plan); err != nil {
		return o, err
	}
	if o.Plan.Actor.Space != space || o.Plan.Actor.Member != v.Actor {
		return o, access.ErrDenied
	}
	o.OperationID = v.ID
	o.Origin = contract.Origin{Source: v.Source, Parent: v.Parent}
	v.Preview = o.Plan.View
	return o, nil
}

func (s *Service) access(ctx context.Context, tx *sql.Tx, a access.Subject, node, point string) error {
	n, err := s.Resolve(ctx, tx, a.Space, node)
	if err != nil {
		return err
	}
	return s.Demand(ctx, tx, point, nodes.Scope(n.Node))
}

func (s *Service) Apply(ctx context.Context, in api.ApplyAction) (api.DeviceAction, error) {
	var out api.DeviceAction
	err := s.Run(ctx, "actions.apply", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var id string
		err := tx.QueryRowContext(ctx, "SELECT id FROM action_operations WHERE space_id=? AND member_id=? AND source='manual' AND request_id=?", a.Space, a.Member, in.PreviewID).Scan(&id)
		if err == nil {
			o, err := s.lookup(ctx, tx, a.Space, id)
			if err != nil {
				return err
			}
			if err := s.access(ctx, tx, a, o.Plan.View.Intent.NodeID, "actions.read"); err != nil {
				return err
			}
			out = o.View
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		p, err := s.preview(ctx, tx, a, in.PreviewID)
		if err != nil {
			return err
		}
		if p.View.Risk == "high" {
			if err = s.Consume(ctx, tx, in.Token, "actions.high", p); err != nil {
				return err
			}
		} else if in.Token != "" {
			return access.ErrInvalid
		}
		out, err = s.enqueue(ctx, tx, p, contract.Origin{Source: "manual"}, in.PreviewID, rand.Text())
		if err != nil {
			return public(err)
		}
		_, err = tx.ExecContext(ctx, "DELETE FROM action_previews WHERE id=?", in.PreviewID)
		return err
	})
	if err != nil {
		return api.DeviceAction{}, err
	}
	return out, nil
}

// Submit is reserved for trusted parent services. Each parent owns its
// idempotency record and checks additional policy inside this transaction.
func (s *Service) Submit(ctx context.Context, tx *sql.Tx, p contract.Plan, origin contract.Origin, key string) (api.DeviceAction, error) {
	return s.SubmitReserved(ctx, tx, p, origin, key, rand.Text())
}

// SubmitReserved accepts an internal operation ID frozen by a parent service.
// The parent must verify that exact ID against its own record in CheckOrigin.
func (s *Service) SubmitReserved(ctx context.Context, tx *sql.Tx, p contract.Plan, origin contract.Origin, key, id string) (api.DeviceAction, error) {
	if origin.Source == "" || origin.Source == "manual" || origin.Parent == "" || key == "" || id == "" || s.CheckOrigin == nil {
		return api.DeviceAction{}, access.ErrDenied
	}
	if err := s.recheck(ctx, tx, p); err != nil {
		return api.DeviceAction{}, public(err)
	}
	return s.enqueue(ctx, tx, p, origin, key, id)
}

func (s *Service) enqueue(ctx context.Context, tx *sql.Tx, p contract.Plan, origin contract.Origin, key, id string) (api.DeviceAction, error) {
	var out api.DeviceAction
	a, in := p.Actor, p.View.Intent
	dispatch := contract.Dispatch{Plan: p, OperationID: id, Origin: origin}
	if origin.Source != "manual" {
		if err := s.CheckOrigin(ctx, tx, dispatch); err != nil {
			return out, err
		}
	}
	if s.CheckReservation != nil {
		if err := s.CheckReservation(ctx, tx, a.Space, in.NodeID, origin); err != nil {
			return out, err
		}
	}
	free, err := s.Available(ctx, tx, a.Space, in.NodeID)
	if err != nil {
		return out, err
	}
	if !free {
		return out, access.ErrConflict
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return out, err
	}
	now := s.Bus.Now()
	deadline := now.Add(time.Duration(in.TimeoutSeconds) * time.Second).UnixMilli()
	if p.NotAfter != 0 {
		deadline = min(deadline, p.NotAfter)
		if deadline <= now.UnixMilli() {
			return out, access.ErrConflict
		}
	}
	if _, err = store.Repeated(tx).ExecContext(ctx, `INSERT INTO action_operations(id,space_id,member_id,request_id,source,parent,accepted_at,deadline,plan)
 VALUES(?,?,?,?,?,?,?,?,?)`, id, a.Space, a.Member, key, origin.Source, origin.Parent, now.UnixMilli(), deadline, raw); err != nil {
		return out, err
	}
	confirm := "none"
	if p.Spec.Confirm != "" {
		confirm = "pending"
	}
	if _, err = store.Repeated(tx).ExecContext(ctx, `INSERT INTO action_targets(operation_id,space_id,node_id,device_id,generation,state,deadline,confirm_key,confirmation)
 VALUES(?,?,?,?,?,'queued',?,?,?)`, id, a.Space, in.NodeID, p.DeviceID, p.View.Generation, deadline, p.Spec.Confirm, confirm); err != nil {
		return out, err
	}
	o := operation{Dispatch: dispatch}
	mode, job := "pull", ""
	if p.Endpoint != nil {
		mode = "push"
		job, err = s.pushJob(ctx, tx, o, now)
		if err != nil {
			return out, err
		}
	}
	if _, err = store.Repeated(tx).ExecContext(ctx, `INSERT INTO action_dispatch(operation_id,space_id,device_id,channel,mode,due_at,job_id)
 VALUES(?,?,?,?,?,?,?)`, id, a.Space, p.DeviceID, p.View.Channel, mode, now.UnixMilli(), job); err != nil {
		return out, err
	}
	if err = s.Bus.Audit(ctx, tx, o.trace(), "actions.accept", "ok"); err != nil {
		return out, err
	}
	row, err := read(ctx, tx, a.Space, id)
	return row.View, err
}

func (s *Service) lookup(ctx context.Context, tx *sql.Tx, space, id string) (operation, error) {
	o, err := read(ctx, tx, space, id)
	if err != nil {
		return o, err
	}
	if live(o.View.State) && o.View.Deadline <= s.Bus.Now().UnixMilli() {
		if err = s.expire(ctx, tx, o); err != nil {
			return operation{}, err
		}
		return read(ctx, tx, space, id)
	}
	return o, nil
}

// Reconciled counts findings for an authorized parent without settling
// deadlines, loading operation payloads or changing the historical outcome.
func (s *Service) Reconciled(ctx context.Context, tx *sql.Tx, space string, origin contract.Origin) (int64, error) {
	if origin.Source == "" || origin.Parent == "" {
		return 0, access.ErrDenied
	}
	var n int64
	err := tx.QueryRowContext(ctx, `SELECT count(*) FROM action_operations a
 JOIN action_targets t ON t.operation_id=a.id AND t.space_id=a.space_id
 WHERE a.space_id=? AND a.source=? AND a.parent=? AND t.state='unknown' AND t.finding<>''`,
		space, origin.Source, origin.Parent).Scan(&n)
	return n, err
}

// Status is for an authorized parent. Only the recorded parent can follow
// its operation across module boundaries.
func (s *Service) Status(ctx context.Context, tx *sql.Tx, space, id string, origin contract.Origin) (api.DeviceAction, error) {
	o, err := s.lookup(ctx, tx, space, id)
	if err != nil {
		return api.DeviceAction{}, err
	}
	if o.Origin != origin || origin.Parent == "" {
		return api.DeviceAction{}, access.ErrDenied
	}
	return o.View, nil
}

func (s *Service) Get(ctx context.Context, in api.ActionRef) (api.DeviceAction, error) {
	var out api.DeviceAction
	err := s.Run(ctx, "actions.get", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		o, err := s.lookup(ctx, tx, a.Space, in.ID)
		if err != nil {
			return err
		}
		if err = s.access(ctx, tx, a, o.View.Preview.Intent.NodeID, "actions.read"); err != nil {
			return err
		}
		out = o.View
		return nil
	})
	if err != nil {
		return api.DeviceAction{}, err
	}
	return out, nil
}
func (s *Service) List(ctx context.Context, q api.ActionQuery) (api.ActionPage, error) {
	out := api.ActionPage{Items: []api.DeviceAction{}}
	err := s.Run(ctx, "actions.history", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if q.Before < 0 || len(q.ReadingID) > 128 {
			return access.ErrInvalid
		}
		if err := s.access(ctx, tx, a, q.NodeID, "actions.read"); err != nil {
			return err
		}
		var rows *sql.Rows
		var err error
		if q.ReadingID != "" {
			rows, err = tx.QueryContext(ctx, `SELECT a.id FROM action_targets t JOIN action_operations a ON a.id=t.operation_id AND a.space_id=t.space_id
 WHERE t.space_id=? AND t.node_id=? AND t.reading_id<>'' AND t.reading_id=? AND t.confirmation='confirmed'
 AND (?=0 OR a.seq<?) ORDER BY a.seq DESC LIMIT 51`, a.Space, q.NodeID, q.ReadingID, q.Before, q.Before)
		} else {
			rows, err = tx.QueryContext(ctx, `SELECT a.id FROM action_operations a JOIN action_targets t ON a.id=t.operation_id
 WHERE a.space_id=? AND t.node_id=? AND (?=0 OR a.seq<?) ORDER BY a.seq DESC LIMIT 51`, a.Space, q.NodeID, q.Before, q.Before)
		}
		if err != nil {
			return err
		}
		ids, err := scanIDs(rows)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if len(out.Items) == 50 {
				out.Next = out.Items[49].Cursor
				break
			}
			o, err := s.lookup(ctx, tx, a.Space, id)
			if err != nil {
				return err
			}
			out.Items = append(out.Items, o.View)
		}
		return nil
	})
	if err != nil {
		return api.ActionPage{}, err
	}
	return out, nil
}

func scanIDs(rows *sql.Rows) ([]string, error) {
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"

	identity "github.com/Yui100901/matrestra/internal/modules/identity/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
	"github.com/Yui100901/matrestra/protocol/device"
)

func auditOutcome(state string) string {
	switch state {
	case "succeeded":
		return "ok"
	case "failed", "unknown":
		return state
	default:
		return "denied"
	}
}
func live(state string) bool { return state == "queued" || state == "sent" || state == "received" }

func (s *Service) stop(ctx context.Context, tx *sql.Tx, o operation, state, reason string) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM action_dispatch WHERE operation_id=?", o.OperationID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE action_targets SET state=?,reason=?,finished_at=? WHERE operation_id=? AND state IN ('queued','sent','received')`, state, reason, s.Bus.Now().UnixMilli(), o.OperationID); err != nil {
		return err
	}
	return s.Bus.Audit(ctx, tx, o.trace(), "actions."+state+"."+reason, auditOutcome(state))
}
func (s *Service) expire(ctx context.Context, tx *sql.Tx, o operation) error {
	if o.View.State == "queued" {
		return s.stop(ctx, tx, o, "blocked", "unsent")
	}
	return s.stop(ctx, tx, o, "unknown", "timeout")
}

func (s *Service) authorizeDispatch(ctx context.Context, tx *sql.Tx, o operation) error {
	err := s.recheck(ctx, tx, o.Plan)
	if err == nil && o.Origin.Source != "manual" {
		if s.CheckOrigin == nil {
			err = access.ErrDenied
		} else {
			err = s.CheckOrigin(ctx, tx, o.Dispatch)
		}
	}
	return err
}

// issue makes the one-way transition to possibly sent. No timer, reconnect,
// query or lease recovery can extract another copy after the writer commits.
func (s *Service) issue(ctx context.Context, tx *sql.Tx, o operation) (*device.Command, error) {
	if o.View.State != "queued" {
		return nil, nil
	}
	p := o.Plan
	err := s.authorizeDispatch(ctx, tx, o)
	if reason := decision(err); reason != "" {
		return nil, s.stop(ctx, tx, o, "blocked", reason)
	}
	if err != nil {
		return nil, err
	}
	now := s.Bus.Now().UnixMilli()
	if now >= o.View.Deadline {
		return nil, s.expire(ctx, tx, o)
	}
	in := p.View.Intent
	cmd := &device.Command{ActionRef: device.ActionRef{OperationID: o.OperationID, Attempt: rand.Text(), Generation: p.View.Generation, Target: in.NodeID},
		DeviceID: p.DeviceID, Capability: in.Capability, Action: in.Action, Inputs: json.RawMessage(in.InputsJSON), Deadline: o.View.Deadline}
	if !cmd.Valid() {
		return nil, access.ErrInvalid
	}
	if p.Spec.Confirm != "" {
		if _, err = tx.ExecContext(ctx, `UPDATE action_targets SET confirmation='superseded'
 WHERE space_id=? AND node_id=? AND state='succeeded' AND confirm_key=? AND confirmation='pending'`, p.Actor.Space, in.NodeID, p.Spec.Confirm); err != nil {
			return nil, err
		}
	}
	var after int64
	if p.Spec.Confirm != "" && s.Reading != nil {
		prior, err := s.Reading(ctx, tx, p.Actor.Space, p.View.Intent.NodeID, p.Spec.Confirm)
		if err != nil {
			return nil, err
		}
		if prior != nil {
			after = prior.Cursor
		}
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM action_dispatch WHERE operation_id=?", o.OperationID); err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO action_attempts(id,operation_id,number,at,outcome) VALUES(?,?,?,?,'sent')`, cmd.Attempt, cmd.OperationID, o.View.Attempts+1, now); err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE action_targets SET state='sent',reason='',attempt=?,sent_at=?,attempts=attempts+1,after_seq=? WHERE operation_id=? AND state='queued'`,
		cmd.Attempt, now, after, cmd.OperationID); err != nil {
		return nil, err
	}
	if err = s.Bus.Audit(ctx, tx, o.trace(), "actions.dispatch", "ok"); err != nil {
		return nil, err
	}
	return cmd, nil
}

func (s *Service) pull(ctx context.Context, tx *sql.Tx, d identity.Subject) (*device.Command, error) {
	var id string
	err := tx.QueryRowContext(ctx, `SELECT operation_id FROM action_dispatch WHERE space_id=? AND device_id=? AND channel=?
 AND mode='pull' AND due_at<=? ORDER BY due_at,operation_id LIMIT 1`, d.Space, d.DeviceID, d.Channel, s.Bus.Now().UnixMilli()).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	o, err := s.lookup(ctx, tx, d.Space, id)
	if err != nil {
		return nil, err
	}
	if o.Plan.Endpoint != nil || o.Plan.DeviceID != d.DeviceID || o.Plan.View.Intent.NodeID != d.NodeID {
		return nil, access.ErrDenied
	}
	return s.issue(ctx, tx, o)
}

func (s *Service) settle(ctx context.Context, tx *sql.Tx, o operation, ev device.Execution) error {
	v := o.View
	if ev.Outcome == "succeeded" && !s.Values(o.Plan.Spec.Outputs, ev.Outputs) {
		return access.ErrInvalid
	}
	now := s.Bus.Now().UnixMilli()
	if !live(v.State) {
		// A late statement is append-only evidence. Neither a timeout nor a
		// manual finding can become a successful operation through a late reply.
		if v.State == "unknown" && ev.Outcome != "unknown" && v.LateOutcome == "" {
			if _, err := tx.ExecContext(ctx, "UPDATE action_targets SET late_outcome=?,late_at=? WHERE operation_id=?", ev.Outcome, now, v.ID); err != nil {
				return err
			}
			return s.Bus.Audit(ctx, tx, o.trace(), "actions.late."+ev.Outcome, "unknown")
		}
		if v.LateOutcome == ev.Outcome || v.State == ev.Outcome && v.OutputsJSON == string(ev.Outputs) {
			return nil
		}
		return access.ErrConflict
	}
	if _, err := tx.ExecContext(ctx, `UPDATE action_targets SET state=?,outputs_json=?,finished_at=?,
 received_at=CASE WHEN received_at=0 THEN ? ELSE received_at END WHERE operation_id=?`,
		ev.Outcome, string(ev.Outputs), now, now, v.ID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE action_attempts SET outcome=? WHERE id=?", ev.Outcome, v.Attempt); err != nil {
		return err
	}
	if err := s.Bus.Audit(ctx, tx, o.trace(), "actions.result."+ev.Outcome, auditOutcome(ev.Outcome)); err != nil {
		return err
	}
	if ev.Outcome == "succeeded" && v.Confirmation == "pending" && s.Reading != nil {
		r, err := s.Reading(ctx, tx, o.Plan.Actor.Space, v.Preview.Intent.NodeID, o.Plan.Spec.Confirm)
		if err != nil {
			return err
		}
		if r != nil {
			return s.confirm(ctx, tx, o, *r)
		}
	}
	return nil
}

func (s *Service) respond(ctx context.Context, tx *sql.Tx, d identity.Subject, q device.ActionRequest) (device.ActionState, error) {
	id := q.OperationID
	var ref device.ActionRef
	if q.Received != nil {
		ref = *q.Received
		id = ref.OperationID
	}
	if q.Result != nil {
		ref = q.Result.ActionRef
		id = ref.OperationID
	}
	var empty device.ActionState
	o, err := s.lookup(ctx, tx, d.Space, id)
	if err != nil {
		return empty, err
	}
	p, v := o.Plan, o.View
	if p.DeviceID != d.DeviceID || p.View.Intent.NodeID != d.NodeID || p.TypeID != d.TypeID || p.KeyVersion != d.KeyVersion || p.View.Intent.Capability != d.Capability {
		return empty, access.ErrDenied
	}
	if q.Mode != "query" {
		if ref.Target != d.NodeID || ref.Generation != d.Generation || ref.Generation != p.View.Generation || ref.Attempt != v.Attempt || v.SentAt == 0 {
			return empty, access.ErrDenied
		}
		if q.Mode == "received" && v.State == "sent" {
			if _, err = tx.ExecContext(ctx, "UPDATE action_targets SET state='received',received_at=? WHERE operation_id=?", s.Bus.Now().UnixMilli(), id); err != nil {
				return empty, err
			}
			if err = s.Bus.Audit(ctx, tx, o.trace(), "actions.received", "ok"); err != nil {
				return empty, err
			}
		} else if q.Result != nil {
			if err = s.settle(ctx, tx, o, q.Result.Execution); err != nil {
				return empty, err
			}
		}
		o, err = read(ctx, tx, d.Space, id)
		if err != nil {
			return empty, err
		}
		v = o.View
	}
	return device.ActionState{OperationID: id, State: v.State, Confirmation: v.Confirmation}, nil
}

// Effect is invoked after identity has checked signature, generation, nonce
// and session. A disabled controller cannot issue new work. An authenticated
// device may still account for an attempt already sent before shutdown.
func (s *Service) Effect(ctx context.Context, tx *sql.Tx, d identity.Subject, req device.Request) (json.RawMessage, device.Code, error) {
	if req.Operation != "action" {
		return nil, device.Unsupported, nil
	}
	var q device.ActionRequest
	if device.Decode(req.Body, &q) != nil || !q.Valid() {
		return nil, device.Invalid, nil
	}
	var reply device.ActionReply
	var err error
	if q.Mode == "pull" {
		if err = s.Bus.RequireSpace(ctx, tx, d.Space); err == nil {
			err = s.Bus.Require(ctx, tx, "actions")
		}
		if err == nil {
			reply.Command, err = s.pull(ctx, tx, d)
		}
	} else {
		var status device.ActionState
		status, err = s.respond(ctx, tx, d, q)
		reply.Status = &status
	}
	switch {
	case errors.Is(err, access.ErrDenied):
		return nil, device.BusinessDenied, nil
	case errors.Is(err, access.ErrConflict):
		return nil, device.Conflict, nil
	case errors.Is(err, access.ErrInvalid):
		return nil, device.Invalid, nil
	case errors.Is(err, work.ErrUnavailable), errors.Is(err, work.ErrFrozen):
		return nil, device.Unavailable, nil
	case err != nil:
		return nil, "", err
	}
	data, err := json.Marshal(reply)
	return data, device.OK, err
}

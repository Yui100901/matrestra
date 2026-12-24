package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

// Observe sees only samples already validated by the telemetry writer.
// A later session or an older reading cannot confirm the previous command.
func (s *Service) Observe(ctx context.Context, tx *sql.Tx, space string, n api.Node, r api.Reading) error {
	if r.Kind != "property" || r.Disposition != "current" {
		return nil
	}
	if err := s.Bus.Require(ctx, tx, "actions"); err != nil {
		if errors.Is(err, work.ErrUnavailable) {
			return nil
		}
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT operation_id FROM action_targets WHERE space_id=? AND node_id=? AND state='succeeded'
 AND confirmation='pending' AND confirm_key=? AND generation=?`, space, n.ID, r.Key, r.Generation)
	if err != nil {
		return err
	}
	ids, err := scanIDs(rows)
	if err != nil {
		return err
	}
	for _, id := range ids {
		o, err := read(ctx, tx, space, id)
		if err != nil {
			return err
		}
		if n.Revision != o.Plan.View.Intent.NodeRevision {
			continue
		}
		if err := s.confirm(ctx, tx, o, r); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) confirm(ctx context.Context, tx *sql.Tx, o operation, r api.Reading) error {
	p := o.Plan
	now := s.Bus.Now().UnixMilli()
	if r.Kind != "property" || r.Disposition != "current" || r.Key != p.Spec.Confirm || r.Quality != "good" || r.Stale ||
		r.FreshUntil <= now || r.SampledAt < o.View.SentAt || r.Generation != p.View.Generation || r.TypeID != p.TypeID || r.Capability != p.View.Intent.Capability {
		return nil
	}
	n, err := s.Resolve(ctx, tx, p.Actor.Space, p.View.Intent.NodeID)
	if errors.Is(err, access.ErrDenied) {
		return nil
	}
	if err != nil {
		return err
	}
	if n.Revision != p.View.Intent.NodeRevision {
		return nil
	}
	var expected, actual any
	if json.Unmarshal([]byte(p.Expected), &expected) != nil || json.Unmarshal([]byte(r.ValueJSON), &actual) != nil || !reflect.DeepEqual(expected, actual) {
		return nil
	}
	changed, err := tx.ExecContext(ctx, `UPDATE action_targets SET confirmation='confirmed',confirmed_at=?,reading_id=?
 WHERE operation_id=? AND state='succeeded' AND confirmation='pending' AND after_seq<?`, now, r.ID, o.OperationID, r.Cursor)
	if err != nil {
		return err
	}
	count, err := changed.RowsAffected()
	if err != nil || count == 0 {
		return err
	}
	return s.Bus.Audit(ctx, tx, o.trace(), "actions.confirm", "ok")
}

type check struct {
	ID, Finding, LateOutcome string
	LateAt                   int64
}

func (s *Service) check(ctx context.Context, tx *sql.Tx, a access.Subject, id, finding string) (check, error) {
	var out check
	if finding != "executed" && finding != "not_executed" {
		return out, access.ErrInvalid
	}
	o, err := s.lookup(ctx, tx, a.Space, id)
	if err != nil {
		return out, err
	}
	if err = s.access(ctx, tx, a, o.Plan.View.Intent.NodeID, "actions.reconcile"); err != nil {
		return out, err
	}
	v := o.View
	if v.State != "unknown" || v.CheckedAt != 0 {
		return out, access.ErrConflict
	}
	return check{ID: id, Finding: finding, LateOutcome: v.LateOutcome, LateAt: v.LateAt}, nil
}
func (s *Service) ReviewCheck(ctx context.Context, in api.ActionCheck) (api.Ticket, error) {
	return s.Confirm(ctx, in.Proof, "actions.reconcile", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		return s.check(ctx, tx, a, in.ID, in.Finding)
	})
}
func (s *Service) CheckResult(ctx context.Context, in api.ApplyCheck) (api.DeviceAction, error) {
	var out api.DeviceAction
	err := s.Run(ctx, "actions.reconcile", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		v, err := s.check(ctx, tx, a, in.ID, in.Finding)
		if err != nil {
			return err
		}
		if err = s.Consume(ctx, tx, in.Token, "actions.reconcile", v); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "UPDATE action_targets SET checked_by=?,checked_at=?,finding=? WHERE operation_id=?", a.Member, s.Bus.Now().UnixMilli(), in.Finding, in.ID); err != nil {
			return err
		}
		o, err := read(ctx, tx, a.Space, in.ID)
		if err != nil {
			return err
		}
		out = o.View
		t := a.Trace(o.Plan.View.Intent.NodeID)
		t.Cause = in.ID
		return s.Bus.Audit(ctx, tx, t, "actions.reconcile."+in.Finding, "ok")
	})
	if err != nil {
		return api.DeviceAction{}, err
	}
	return out, nil
}

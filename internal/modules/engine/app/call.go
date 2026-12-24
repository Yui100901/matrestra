package app

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/domain"
)

// The caller names a child graph and entry. Exactly one live rule must
// name this parent version and actor; freeze its revision before leasing.
func (s *Service) bindCall(ctx context.Context, tx *sql.Tx, x execution, d domain.Dispatch, job string) error {
	rows, err := tx.QueryContext(ctx, `SELECT id FROM engine_rules WHERE space_id=? AND graph_id=? AND source='FLOW_CALL'
  AND enabled=1 AND upstream=? AND upstream_version=?`, x.ActorRecord.Space, d.Inputs[0].Value, x.GraphID, x.Version)
	if err != nil {
		return err
	}
	defer rows.Close()
	var bound api.RuleRef
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		r, err := readRule(ctx, tx, x.ActorRecord.Space, id)
		if err != nil {
			return err
		}
		if r.actor != x.ActorRecord || r.Spec.Entry != d.Inputs[1].Value {
			continue
		}
		if bound.ID != "" {
			return nil
		}
		bound = r.RuleRef
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if bound.ID == "" {
		return nil
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO engine_dispatch(space_id,job,rule_id,revision) VALUES(?,?,?,?)", x.ActorRecord.Space, job, bound.ID, bound.Revision)
	return err
}

func (s *Service) commitCall(ctx context.Context, tx *sql.Tx, op Operation) (domain.Result, error) {
	failed := domain.Result{Status: "failed", Reason: "call_rejected"}
	var ref api.RuleRef
	err := tx.QueryRowContext(ctx, "SELECT rule_id,revision FROM engine_dispatch WHERE space_id=? AND job=?", op.Actor.Space, op.Job.ID).Scan(&ref.ID, &ref.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		return failed, nil
	}
	if err != nil {
		return failed, err
	}
	out, err := s.Call(ctx, tx, op, ref, nil)
	if err != nil {
		return failed, err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM engine_dispatch WHERE space_id=? AND job=?", op.Actor.Space, op.Job.ID); err != nil {
		return failed, err
	}
	if out.Reason != "started" && out.Reason != "duplicate" {
		return failed, nil
	}
	return domain.Result{Status: "success", Outputs: []api.GraphValue{{Name: "run", Value: out.RunID}}}, nil
}

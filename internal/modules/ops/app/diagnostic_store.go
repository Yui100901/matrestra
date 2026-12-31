package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ops/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func (s *Service) diagnosticAudit(ctx context.Context, tx *sql.Tx, d diagnostic) error {
	trace := d.Plan.Actor.Trace(d.Plan.Target.NodeID)
	trace.Cause = d.Plan.ID
	outcome := "ok"
	switch d.Status {
	case "rejected":
		outcome = "denied"
	case "offline", "timeout", "failed":
		outcome = "failed"
	case "unknown":
		outcome = "unknown"
	}
	return s.Bus.Audit(ctx, tx, trace, "ops.diagnostic."+d.Plan.Target.Channel+"."+d.Status, outcome)
}

func (s *Service) insertDiagnostic(ctx context.Context, tx *sql.Tx, d diagnostic) error {
	p := d.Plan
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO ops_diagnostics(space_id,operation_id,node_id,member,channel,created_at,deadline,status,reason,output,snapshot)
 VALUES(?,?,?,?,?,?,?,?,?,'',?)`, p.Actor.Space, p.ID, p.Target.NodeID, p.Actor.Member, p.Target.Channel, d.Created, d.Deadline, d.Status, d.Reason, raw); err != nil {
		return err
	}
	if p.Target.Channel == "ssh" && d.Status == "queued" {
		trace := p.Actor.Trace(p.Target.NodeID)
		trace.Cause = p.ID
		if _, err = s.Bus.Enqueue(ctx, tx, trace, work.Spec{Module: "ops", Kind: "diagnostic", Recovery: work.Retry}, s.Bus.Now()); err != nil {
			return err
		}
	}
	return s.diagnosticAudit(ctx, tx, d)
}

func scanDiagnostic(row interface{ Scan(...any) error }) (diagnostic, error) {
	var raw []byte
	var d diagnostic
	if err := row.Scan(&raw, &d.Status, &d.Reason, &d.Output, &d.Created, &d.Deadline); err != nil {
		return d, err
	}
	err := json.Unmarshal(raw, &d.Plan)
	return d, err
}

func findDiagnostic(ctx context.Context, tx *sql.Tx, space, id, node string) (diagnostic, error) {
	d, err := scanDiagnostic(tx.QueryRowContext(ctx, "SELECT snapshot,status,reason,output,created_at,deadline FROM ops_diagnostics WHERE space_id=? AND operation_id=? AND node_id=?", space, id, node))
	if err == nil && (d.Plan.Actor.Space != space || d.Plan.ID != id || d.Plan.Target.NodeID != node) {
		return d, access.ErrConflict
	}
	return d, err
}

func (s *Service) transition(ctx context.Context, tx *sql.Tx, d *diagnostic, status, reason, output string) error {
	p := d.Plan
	res, err := tx.ExecContext(ctx, `UPDATE ops_diagnostics SET status=?,reason=?,output=?,deadline=?
 WHERE space_id=? AND operation_id=? AND node_id=? AND status=?`, status, reason, output, d.Deadline, p.Actor.Space, p.ID, p.Target.NodeID, d.Status)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return access.ErrConflict
	}
	d.Status, d.Reason, d.Output = status, reason, output
	return s.diagnosticAudit(ctx, tx, *d)
}

// A deadline before start proves there was no execution. Once started, a
// missing receipt is unknown. A new lease must never issue it again.
func (s *Service) expire(ctx context.Context, tx *sql.Tx, d *diagnostic, now int64) error {
	if d.Deadline > now {
		return nil
	}
	switch d.Status {
	case "queued", "offered":
		return s.transition(ctx, tx, d, "timeout", "expired", "")
	case "running":
		return s.transition(ctx, tx, d, "unknown", "receipt", "")
	}
	return nil
}

func (s *Service) expireDiagnostic(ctx context.Context, tx *sql.Tx, space, node string, now int64) error {
	d, err := scanDiagnostic(tx.QueryRowContext(ctx, `SELECT snapshot,status,reason,output,created_at,deadline FROM ops_diagnostics WHERE space_id=? AND node_id=?
 AND status IN ('queued','offered','running') AND deadline<=?`, space, node, now))
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.expire(ctx, tx, &d, now)
}

func (s *Service) DiagnosticRead(ctx context.Context, in api.OpsDiagnosticQuery) (api.OpsDiagnosticPage, error) {
	out := api.OpsDiagnosticPage{Items: []api.OpsDiagnosticReceipt{}}
	err := s.Run(ctx, "ops.diagnostic_read", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if in.ID == "" && in.NodeID == "" || in.ID != "" && !domain.ID.MatchString(in.ID) || in.NodeID != "" && !domain.ID.MatchString(in.NodeID) {
			return access.ErrInvalid
		}
		var rows *sql.Rows
		var err error
		if in.ID != "" {
			rows, err = tx.QueryContext(ctx, `SELECT snapshot,status,reason,output,created_at,deadline FROM ops_diagnostics WHERE space_id=? AND member=? AND operation_id=? AND (?='' OR node_id=?) ORDER BY node_id LIMIT 32`, a.Space, a.Member, in.ID, in.NodeID, in.NodeID)
		} else {
			rows, err = tx.QueryContext(ctx, `SELECT snapshot,status,reason,output,created_at,deadline FROM ops_diagnostics WHERE space_id=? AND member=? AND node_id=? ORDER BY created_at DESC,operation_id LIMIT 10`, a.Space, a.Member, in.NodeID)
		}
		if err != nil {
			return err
		}
		defer rows.Close()
		var list []diagnostic
		for rows.Next() {
			d, err := scanDiagnostic(rows)
			if err != nil {
				return err
			}
			if d.Plan.Actor.Space != a.Space || d.Plan.Actor.Member != a.Member || d.Plan.Actor.Principal != a.Principal {
				return access.ErrDenied
			}
			list = append(list, d)
		}
		if err = rows.Err(); err != nil {
			return err
		}
		now := s.Bus.Now().UnixMilli()
		for _, d := range list {
			if err = s.canReadDiagnostic(ctx, tx, a, d.Plan.Target); err != nil {
				if errors.Is(err, access.ErrDenied) {
					continue
				}
				return err
			}
			if err = s.expire(ctx, tx, &d, now); err != nil {
				return err
			}
			out.Items = append(out.Items, d.receipt())
		}
		if in.ID != "" && len(out.Items) == 0 {
			return access.ErrDenied
		}
		return nil
	})
	if err != nil {
		return api.OpsDiagnosticPage{}, err
	}
	return out, nil
}

func (s *Service) DiagnosticCancel(ctx context.Context, in api.OpsDiagnosticQuery) (api.OpsDiagnosticPage, error) {
	var out api.OpsDiagnosticPage
	err := s.Run(ctx, "ops.diagnostic_cancel", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		d, err := findDiagnostic(ctx, tx, a.Space, in.ID, in.NodeID)
		if err != nil || d.Plan.Actor.Member != a.Member || d.Plan.Actor.Principal != a.Principal {
			return access.ErrDenied
		}
		if err = s.canReadDiagnostic(ctx, tx, a, d.Plan.Target); err != nil {
			return err
		}
		if err = s.Background(ctx, tx, a, "ops.command", scope(in.NodeID)); err != nil {
			return err
		}
		if err = s.expire(ctx, tx, &d, s.Bus.Now().UnixMilli()); err != nil {
			return err
		}
		if d.Status == "queued" || d.Status == "offered" {
			if err = s.transition(ctx, tx, &d, "cancelled", "operator", ""); err != nil {
				return err
			}
		}
		out.Items = []api.OpsDiagnosticReceipt{d.receipt()}
		return nil
	})
	if err != nil {
		return api.OpsDiagnosticPage{}, err
	}
	return out, nil
}

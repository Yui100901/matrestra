package work

import (
	"context"
	"database/sql"
)

type AuditFilter struct {
	Before, Field, Query, Outcome string
	Start, End                    int64
}

// Only operation numbers already exposed by a business receipt are safe for
// the audit projection. An arbitrary trace can contain private session IDs.
// The accept marker and the event must be in the very same space.
const businessTrace = `EXISTS(SELECT 1 FROM audit_records m
 WHERE m.space_id=r.space_id AND m.cause=r.cause AND m.action IN ('batches.accept','actions.accept'))`

// AuditPage reads only redacted fields inside the caller's authorization
// transaction. Resolve the last row's random ID within the same space. The
// global sequence and activity in other spaces never leave the database.
func (b *Bus) AuditPage(ctx context.Context, tx *sql.Tx, space string, filter AuditFilter) ([]Record, string, error) {
	const size = 100
	query := `SELECT id,subject,target,action,outcome,at,CASE WHEN ` + businessTrace +
		` THEN r.cause ELSE '' END FROM audit_records r WHERE space_id=?`
	order, op := "DESC", "<"
	if filter.Field == "cause" {
		order, op = "ASC", ">"
	}
	args := []any{space}
	if filter.Before != "" {
		query += " AND seq " + op + " (SELECT seq FROM audit_records WHERE space_id=? AND id=?)"
		args = append(args, space, filter.Before)
	}
	if filter.Start != 0 {
		query += " AND at>=?"
		args = append(args, filter.Start)
	}
	if filter.End != 0 {
		query += " AND at<?"
		args = append(args, filter.End)
	}
	if filter.Outcome != "" {
		query += " AND outcome=?"
		args = append(args, filter.Outcome)
	}
	if filter.Query != "" {
		switch filter.Field {
		case "cause":
			query += " AND cause=? AND " + businessTrace
		case "subject":
			query += " AND instr(lower(subject),lower(?))>0"
		case "target":
			query += " AND instr(lower(target),lower(?))>0"
		case "action":
			query += " AND instr(lower(action),lower(?))>0"
		case "":
			query += " AND (instr(lower(action),lower(?))>0 OR instr(lower(subject),lower(?))>0 OR instr(lower(target),lower(?))>0 OR (cause=? AND " + businessTrace + "))"
			args = append(args, filter.Query, filter.Query, filter.Query)
		default:
			return nil, "", ErrInvalid
		}
		args = append(args, filter.Query)
	}
	rows, err := tx.QueryContext(ctx, query+" ORDER BY seq "+order+" LIMIT ?", append(args, size+1)...)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	var last string
	var list []Record
	for rows.Next() {
		if len(list) == size {
			return list, last, nil
		}
		var r Record
		if err := rows.Scan(&last, &r.Subject, &r.Target, &r.Action, &r.Outcome, &r.At, &r.Cause); err != nil {
			return nil, "", err
		}
		list = append(list, r)
	}
	return list, "", rows.Err()
}

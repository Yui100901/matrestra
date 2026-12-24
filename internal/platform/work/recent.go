package work

import (
	"context"
	"database/sql"
)

type AuditFilter struct {
	Before, Field, Query, Outcome string
	Start, End                    int64
}

// AuditPage reads only redacted fields inside the caller's authorization
// transaction. Resolve the last row's random ID within the same space. The
// global sequence and activity in other spaces never leave the database.
func (b *Bus) AuditPage(ctx context.Context, tx *sql.Tx, space string, filter AuditFilter) ([]Record, string, error) {
	const size = 100
	query := `SELECT id,subject,target,action,outcome,at FROM audit_records WHERE space_id=?`
	args := []any{space}
	if filter.Before != "" {
		query += " AND seq < (SELECT seq FROM audit_records WHERE space_id=? AND id=?)"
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
		case "subject":
			query += " AND instr(lower(subject),lower(?))>0"
		case "target":
			query += " AND instr(lower(target),lower(?))>0"
		case "action":
			query += " AND instr(lower(action),lower(?))>0"
		case "":
			query += " AND (instr(lower(action),lower(?))>0 OR instr(lower(subject),lower(?))>0 OR instr(lower(target),lower(?))>0)"
			args = append(args, filter.Query, filter.Query)
		default:
			return nil, "", ErrInvalid
		}
		args = append(args, filter.Query)
	}
	rows, err := tx.QueryContext(ctx, query+" ORDER BY seq DESC LIMIT ?", append(args, size+1)...)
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
		if err := rows.Scan(&last, &r.Subject, &r.Target, &r.Action, &r.Outcome, &r.At); err != nil {
			return nil, "", err
		}
		list = append(list, r)
	}
	return list, "", rows.Err()
}

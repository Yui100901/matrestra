package work

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
)

type AuditFilter struct {
	Category, ActionAlias                 string
	People, Subjects, Targets, Operations []string
	Before, Field, Query, Outcome         string
	Start, End                            int64
}

// Only operation numbers already exposed by a business receipt are safe for
// the audit projection. An arbitrary trace can contain private session IDs.
// The accept marker and the event must be in the very same space.
const businessTrace = `EXISTS(SELECT 1 FROM audit_records m
 WHERE m.space_id=r.space_id AND m.cause=r.cause AND (m.action IN ('batches.accept','actions.accept')
 OR (m.action='ops.host_accept' AND m.outcome='ok' AND m.target=m.cause)))`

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
	// Encode ID sets once. Filtering a page after LIMIT can miss the only
	// human event in thousands of device exchanges.
	set := func(column string, ids []string) string {
		encoded, _ := json.Marshal(ids)
		args = append(args, string(encoded))
		return column + " IN (SELECT value FROM json_each(?))"
	}
	switch filter.Category {
	case "people":
		query += " AND " + set("subject", filter.People)
	case "devices":
		query += " AND (action='identity.exchange' OR action GLOB 'identity.device.*')"
	case "":
	default:
		return nil, "", ErrInvalid
	}
	if filter.Query != "" {
		var terms []string
		contains := func(col string, query string) {
			args = append(args, query)
			terms = append(terms, "instr(lower("+col+"),lower(?))>0")
		}
		if filter.Field == "subject" || filter.Field == "" {
			contains("subject", filter.Query)
			if len(filter.Subjects) > 0 {
				terms = append(terms, set("subject", filter.Subjects))
			}
		}
		if filter.Field == "target" || filter.Field == "" {
			contains("target", filter.Query)
			if len(filter.Targets) > 0 {
				terms = append(terms, set("target", filter.Targets))
			}
		}
		if filter.Field == "action" || filter.Field == "" {
			contains("action", filter.Query)
			if filter.ActionAlias != "" {
				contains("action", filter.ActionAlias)
			}
			if len(filter.Operations) > 0 {
				terms = append(terms, "("+set("cause", filter.Operations)+" AND "+businessTrace+")")
			}
		}
		if filter.Field == "cause" || filter.Field == "" {
			terms = append(terms, "(cause=? AND "+businessTrace+")")
			args = append(args, filter.Query)
		}
		if len(terms) == 0 {
			return nil, "", ErrInvalid
		}
		query += " AND (" + strings.Join(terms, " OR ") + ")"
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

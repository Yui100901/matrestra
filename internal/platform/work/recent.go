package work

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
)

type AuditFilter struct {
	Limit                                 int
	Category, ActionAlias                 string
	People, Subjects, Targets, Operations []string
	Before, Field, Query, Outcome         string
	Subject, Target                       string
	Start, End                            int64
}

// Term drives both permission-filtered directory lookups and the SQL
// predicates. Combined searches must never fall back to a receipt lookup.
func (f AuditFilter) Term(field string) string {
	if f.Field == "combined" {
		switch field {
		case "action":
			return f.Query
		case "subject":
			return f.Subject
		case "target":
			return f.Target
		}
		return ""
	}
	if f.Field == "" || f.Field == field {
		return f.Query
	}
	return ""
}

// Only operation numbers already exposed by a business receipt are safe for
// the audit projection. An arbitrary trace can contain private session IDs.
// The accept marker and the event must be in the very same space.
const businessTrace = `EXISTS(SELECT 1 FROM audit_records m
 WHERE m.space_id=r.space_id AND m.cause=r.cause AND (m.action IN ('batches.accept','actions.accept')
 OR (m.action IN ('ops.host_accept','ops.diagnostic.accept') AND m.outcome='ok' AND m.target=m.cause)))`

// A search result contains only matched field names, never additional
// directory entries or the original (unredacted) trace.
type AuditHit struct {
	Record
	Matched []string
}

var auditFields = [...]string{"action", "subject", "target", "cause"}

// HasBusinessTrace is independent of the current cursor and filters. Even
// if a page contains only target hits, a shortcut may use a receipt already
// visible in this space. Never turn a free-form query into a shareable link.
func (b *Bus) HasBusinessTrace(ctx context.Context, tx *sql.Tx, space, cause string) (bool, error) {
	if !valid(cause) {
		return false, nil
	}
	var ok bool
	err := tx.QueryRowContext(ctx, "SELECT "+businessTrace+" FROM (SELECT ? AS space_id, ? AS cause) r", space, cause).Scan(&ok)
	return ok, err
}

// AuditPage reads only redacted fields inside the caller's authorization
// transaction. Resolve the last row's random ID within the same space. The
// global sequence and activity in other spaces never leave the database.
func (b *Bus) AuditPage(ctx context.Context, tx *sql.Tx, space string, filter AuditFilter) ([]AuditHit, string, error) {
	size := filter.Limit
	if size == 0 {
		size = 100
	} else if size < 0 || size > 100 {
		return nil, "", ErrInvalid
	}
	var args []any
	// Encode ID sets once. Filtering a page after LIMIT can miss the only
	// human event in thousands of device exchanges.
	set := func(column string, ids []string) string {
		encoded, _ := json.Marshal(ids)
		args = append(args, string(encoded))
		return column + " IN (SELECT value FROM json_each(?))"
	}
	// Use the same SQL predicates to filter and explain the page. In
	// particular, directory matches and action aliases cannot be derived
	// from the displayed (possibly abbreviated) identifiers in the client.
	// The outer SELECT filters before LIMIT and emits each event once.
	var fields, conditions []string
	contains := func(col string, query string) string {
		args = append(args, query)
		return "instr(lower(" + col + "),lower(?))>0"
	}
	for _, name := range auditFields {
		expr := "0"
		if term := filter.Term(name); term != "" {
			conditions = append(conditions, "hit_"+name)
			switch name {
			case "cause":
				expr = "cause=? AND " + businessTrace
				args = append(args, term)
			case "action":
				expr = contains(name, term)
				if filter.ActionAlias != "" {
					expr += " OR " + contains(name, filter.ActionAlias)
				}
				if len(filter.Operations) > 0 {
					expr += " OR (" + set("cause", filter.Operations) + " AND " + businessTrace + ")"
				}
			case "subject":
				expr = contains(name, term)
				if len(filter.Subjects) > 0 {
					expr += " OR " + set(name, filter.Subjects)
				}
			case "target":
				expr = contains(name, term)
				if len(filter.Targets) > 0 {
					expr += " OR " + set(name, filter.Targets)
				}
			}
		}
		fields = append(fields, "("+expr+") AS hit_"+name)
	}

	source := ` FROM audit_records r WHERE space_id=?`
	order, op := "DESC", "<"
	if filter.Field == "cause" {
		order, op = "ASC", ">"
	}
	args = append(args, space)
	if filter.Before != "" {
		source += " AND seq " + op + " (SELECT seq FROM audit_records WHERE space_id=? AND id=?)"
		args = append(args, space, filter.Before)
	}
	if filter.Start != 0 {
		source += " AND at>=?"
		args = append(args, filter.Start)
	}
	if filter.End != 0 {
		source += " AND at<?"
		args = append(args, filter.End)
	}
	if filter.Outcome != "" {
		source += " AND outcome=?"
		args = append(args, filter.Outcome)
	}
	const devices = "(action='identity.exchange' OR action GLOB 'identity.device.*')"
	switch filter.Category {
	case "people":
		source += " AND " + set("subject", filter.People)
	case "devices":
		source += " AND " + devices
	case "system":
		// Keep the complement explicit: a timer acting for a member is
		// still attributed to that member. Never expose the raw actor.
		source += " AND NOT " + devices
		if len(filter.People) != 0 {
			source += " AND NOT (" + set("subject", filter.People) + ")"
		}
	case "":
	default:
		return nil, "", ErrInvalid
	}
	query := `SELECT id,subject,target,action,outcome,at,safe_cause,hit_action,hit_subject,hit_target,hit_cause
 FROM (SELECT seq,id,subject,target,action,outcome,at,CASE WHEN ` + businessTrace +
		` THEN r.cause ELSE '' END AS safe_cause,` + strings.Join(fields, ",") + source + ")"
	if len(conditions) > 0 {
		join := " OR "
		if filter.Field == "combined" {
			join = " AND "
		}
		query += " WHERE " + strings.Join(conditions, join)
	} else if filter.Query != "" || filter.Field == "combined" {
		return nil, "", ErrInvalid
	}
	rows, err := tx.QueryContext(ctx, query+" ORDER BY seq "+order+" LIMIT ?", append(args, size+1)...)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	var last string
	var list []AuditHit
	for rows.Next() {
		if len(list) == size {
			return list, last, nil
		}
		var r AuditHit
		var hits [len(auditFields)]bool
		if err := rows.Scan(&last, &r.Subject, &r.Target, &r.Action, &r.Outcome, &r.At, &r.Cause, &hits[0], &hits[1], &hits[2], &hits[3]); err != nil {
			return nil, "", err
		}
		if filter.Field == "" || filter.Field == "combined" {
			for i, matched := range hits {
				if matched {
					r.Matched = append(r.Matched, auditFields[i])
				}
			}
		}
		list = append(list, r)
	}
	return list, "", rows.Err()
}

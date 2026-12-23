package work

import (
	"context"
	"database/sql"
)

// Recent reads a bounded window in the caller's authorization transaction.
// The global principal, cause and request content are not returned.
func (b *Bus) Recent(ctx context.Context, tx *sql.Tx, space string) ([]Record, error) {
	rows, err := tx.QueryContext(ctx, `SELECT subject,target,action,outcome,at FROM audit_records
 WHERE space_id=? ORDER BY seq DESC LIMIT 100`, space)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Record
	for rows.Next() {
		var r Record
		if err := rows.Scan(&r.Subject, &r.Target, &r.Action, &r.Outcome, &r.At); err != nil {
			return nil, err
		}
		list = append(list, r)
	}
	return list, rows.Err()
}

package work

import (
	"context"
	"database/sql"
	"encoding/json"
)

// TargetEvidence omits raw traces, principal IDs and global sequence numbers.
// The caller must authorize audit access and each target in this transaction.
type TargetEvidence struct {
	ID, Target, Subject, Action, Outcome string
	At                                   int64
}

func (b *Bus) TargetAudit(ctx context.Context, tx *sql.Tx, space string, targets []string, start, end int64) ([]TargetEvidence, error) {
	if len(targets) == 0 {
		return nil, nil
	}
	encoded, err := json.Marshal(targets)
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT id,target,subject,action,outcome,at FROM audit_records
 WHERE space_id=? AND target IN (SELECT value FROM json_each(?)) AND at BETWEEN ? AND ?
 ORDER BY at DESC,id DESC`, space, string(encoded), start, end)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TargetEvidence
	for rows.Next() {
		var r TargetEvidence
		if err := rows.Scan(&r.ID, &r.Target, &r.Subject, &r.Action, &r.Outcome, &r.At); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

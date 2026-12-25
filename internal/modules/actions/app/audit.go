package app

import (
	"context"
	"database/sql"
)

// AuditOperations matches the action key recorded in each immutable plan,
// even when the node's current schema has changed. No plan leaves the module.
func AuditOperations(ctx context.Context, tx *sql.Tx, space, key string) (map[string]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT a.id,t.node_id FROM action_operations a
 JOIN action_targets t ON t.operation_id=a.id AND t.space_id=a.space_id
 WHERE a.space_id=? AND json_extract(CAST(a.plan AS TEXT),'$.View.intent.action')=?`, space, key)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	refs := map[string]string{}
	for rows.Next() {
		var id, node string
		if err := rows.Scan(&id, &node); err != nil {
			return nil, err
		}
		refs[id] = node
	}
	return refs, rows.Err()
}

package app

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
)

// PlacementDigest pins all current group revisions without disclosing other
// group members to a consumer of a single node.
func PlacementDigest(ctx context.Context, tx *sql.Tx, space, id string) (string, error) {
	digest, _, err := placements(ctx, tx, space, id)
	return digest, err
}

func placements(ctx context.Context, tx *sql.Tx, space, id string) (string, bool, error) {
	rows, err := tx.QueryContext(ctx, `SELECT m.group_id,g.revision,m.scene_role FROM node_members m
 JOIN node_groups g ON g.id=m.group_id AND g.space_id=m.space_id
 WHERE m.space_id=? AND m.node_id=? AND g.retired=0 ORDER BY m.group_id`, space, id)
	if err != nil {
		return "", false, err
	}
	defer rows.Close()
	h := sha256.New()
	found := false
	for rows.Next() {
		found = true
		var group, role string
		var revision int64
		if err := rows.Scan(&group, &revision, &role); err != nil {
			return "", false, err
		}
		if err := json.NewEncoder(h).Encode([]any{group, revision, role}); err != nil {
			return "", false, err
		}
	}
	return hex.EncodeToString(h.Sum(nil)), found, rows.Err()
}

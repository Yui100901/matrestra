package app

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
)

// Bind the actual references to the review without disclosing links,
// other members, or snapshot identifiers in a preview.
type dependencies struct {
	Links   string
	Groups  string
	Grouped bool
	Frozen  string
}

func (s *Service) dependencies(ctx context.Context, tx *sql.Tx, space, id string) (dependencies, error) {
	var d dependencies
	var err error
	d.Links, err = s.Index.ReferenceDigest(ctx, tx, space, id)
	if err != nil {
		return d, err
	}
	d.Groups, d.Grouped, err = placements(ctx, tx, space, id)
	if err != nil || !d.Grouped {
		return d, err
	}
	// Group membership follows live node revisions. Only a snapshot matching
	// the current group AND every current node revision can become stale.
	rows, err := tx.QueryContext(ctx, `SELECT s.id FROM node_members m
 JOIN node_groups g ON g.space_id=m.space_id AND g.id=m.group_id AND g.retired=0
 JOIN node_snapshots s ON s.space_id=g.space_id AND s.group_id=g.id AND s.revision=g.revision
 WHERE m.space_id=? AND m.node_id=? AND NOT EXISTS (
   SELECT 1 FROM json_each(CAST(s.frozen AS TEXT),'$.group.members') f
   LEFT JOIN node_instances n ON n.space_id=s.space_id AND n.id=json_extract(f.value,'$.id')
   WHERE n.id IS NULL OR n.retired=1 OR n.revision<>json_extract(f.value,'$.revision')
 ) ORDER BY s.id`, space, id)
	if err != nil {
		return d, err
	}
	defer rows.Close()
	// A different snapshot may replace a stale one with no change to the count.
	h := sha256.New()
	enc := json.NewEncoder(h)
	found := false
	for rows.Next() {
		var snapshot string
		if err := rows.Scan(&snapshot); err != nil {
			return d, err
		}
		if err := enc.Encode(snapshot); err != nil {
			return d, err
		}
		found = true
	}
	if found {
		d.Frozen = hex.EncodeToString(h.Sum(nil))
	}
	return d, rows.Err()
}

package app

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"

	"github.com/Yui100901/matrestra/api"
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
	current, err := snapshotGroups(ctx, tx, space, id)
	if err != nil || len(current) == 0 {
		return d, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT s.id,s.group_id,s.frozen FROM node_members m
 JOIN node_groups g ON g.space_id=m.space_id AND g.id=m.group_id AND g.retired=0
 JOIN node_snapshots s ON s.space_id=g.space_id AND s.group_id=g.id AND s.revision=g.revision AND s.cancelled_at IS NULL
 WHERE m.space_id=? AND m.node_id=? ORDER BY s.id`, space, id)
	if err != nil {
		return d, err
	}
	defer rows.Close()
	// A different snapshot may replace a stale one with no change to the count.
	h := sha256.New()
	enc := json.NewEncoder(h)
	found := false
	for rows.Next() {
		var snapshot, groupID string
		var raw []byte
		if err := rows.Scan(&snapshot, &groupID, &raw); err != nil {
			return d, err
		}
		var frozen api.FrozenGroup
		if err := json.Unmarshal(raw, &frozen); err != nil {
			return d, err
		}
		if !sameGroup(current[groupID], frozen.Group) {
			continue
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

// Load the members of each candidate group once, in the order used by groups.
// A retired member has revision zero and cannot match its frozen placement.
// These unfiltered dependencies are internal to the transaction.
func snapshotGroups(ctx context.Context, tx *sql.Tx, space, id string) (map[string]api.NodeGroup, error) {
	rows, err := tx.QueryContext(ctx, `SELECT g.id,g.name,g.revision,p.node_id,p.scene_role,coalesce(n.revision,0)
 FROM node_members m
 JOIN node_groups g ON g.space_id=m.space_id AND g.id=m.group_id AND g.retired=0
 JOIN node_members p ON p.space_id=g.space_id AND p.group_id=g.id
 LEFT JOIN node_instances n ON n.space_id=p.space_id AND n.id=p.node_id AND n.retired=0
 WHERE m.space_id=? AND m.node_id=? AND EXISTS (
 SELECT 1 FROM node_snapshots s WHERE s.space_id=g.space_id AND s.group_id=g.id AND s.revision=g.revision AND s.cancelled_at IS NULL
 ) ORDER BY g.id,p.node_id`, space, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]api.NodeGroup)
	for rows.Next() {
		var g api.NodeGroup
		var p api.NodePlacement
		if err := rows.Scan(&g.ID, &g.Name, &g.Revision, &p.ID, &p.SceneRole, &p.Revision); err != nil {
			return nil, err
		}
		g.Members = append(out[g.ID].Members, p)
		out[g.ID] = g
	}
	return out, rows.Err()
}

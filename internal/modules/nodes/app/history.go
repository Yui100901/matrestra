package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Authorize the current, active object before reading its private revisions.
// Old addresses, capabilities and names never leave this boundary.
func (s *Service) History(ctx context.Context, ref api.NodeRef) ([]api.NodeRevision, error) {
	out := []api.NodeRevision{}
	err := s.LocalRead(ctx, "nodes.history", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		n, err := Resolve(ctx, tx, a.Space, ref.ID)
		if err != nil {
			return err
		}
		if err := s.Demand(ctx, tx, "nodes.read", contract.Scope(n.Node)); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT revision,changed_at,detail FROM node_revisions
 WHERE space_id=? AND node_id=? ORDER BY revision DESC LIMIT 30`, a.Space, ref.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var row api.NodeRevision
			var data []byte
			var detail api.NodeDetail
			if err := rows.Scan(&row.Revision, &row.ChangedAt, &data); err != nil {
				return err
			}
			if err := json.Unmarshal(data, &detail); err != nil {
				return err
			}
			row.Version, row.Endpoints = detail.Version, len(detail.Endpoints)
			out = append(out, row)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// The existing "referenced" bit still blocks a retirement even if the
// operator cannot see the other members or the source of a reference.
// Only report whole visible groups and snapshots that would still match
// the current membership and revision, using the same rules as Snapshots.
func (s *Service) groupEffects(ctx context.Context, tx *sql.Tx, a access.Subject, id string) ([]api.NodeGroupEffect, error) {
	review := s.Check(ctx, tx, "nodes.approve")
	if review != nil {
		if !errors.Is(review, access.ErrDenied) {
			return nil, review
		}
		if err := s.Check(ctx, tx, "nodes.groups"); err != nil {
			if errors.Is(err, access.ErrDenied) {
				return nil, nil
			}
			return nil, err
		}
	}
	read, err := s.ScopeFilter(ctx, tx, "nodes.read")
	if errors.Is(err, access.ErrDenied) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	visible, err := groups(ctx, tx, a.Space, "", read)
	if err != nil {
		return nil, err
	}
	current := map[string]api.NodeGroup{}
	for _, g := range visible {
		if slices.ContainsFunc(g.Members, func(m api.NodePlacement) bool { return m.ID == id }) {
			current[g.ID] = g
		}
	}
	if len(current) == 0 {
		return nil, nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT s.frozen,s.requester,s.reviewer,coalesce(s.approved_at,0)
 FROM node_members m JOIN node_groups g ON g.space_id=m.space_id AND g.id=m.group_id
 JOIN node_snapshots s ON s.space_id=g.space_id AND s.group_id=g.id AND s.revision=g.revision AND s.cancelled_at IS NULL
 WHERE m.space_id=? AND m.node_id=? AND g.retired=0`, a.Space, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := map[string]int{}
	for rows.Next() {
		x, err := loadSnapshot(rows)
		if err != nil {
			return nil, err
		}
		g := x.Frozen.Group
		if live, ok := current[g.ID]; ok && sameGroup(live, g) && (review == nil || x.Owner.Person == a.Person) {
			counts[g.ID]++
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]api.NodeGroupEffect, 0, len(current))
	for _, g := range visible {
		if _, ok := current[g.ID]; ok {
			out = append(out, api.NodeGroupEffect{ID: g.ID, Name: g.Name, Revision: g.Revision, Snapshots: counts[g.ID]})
		}
	}
	return out, nil
}

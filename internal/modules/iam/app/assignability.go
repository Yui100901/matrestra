package app

import (
	"context"
	"database/sql"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
)

type delegationStatus struct {
	state   string
	version int64
}

// Rank all envelopes, including old versions. An expired or revoked copy
// must never hide another active delegation. Do not union partial scopes.
func (s *Service) delegationStatus(ctx context.Context, tx *sql.Tx, a identity) (map[string]delegationStatus, error) {
	rows, err := tx.QueryContext(ctx, `SELECT l.permission,l.capability_version,l.starts_at,l.ends_at,
 l.revoked_at IS NOT NULL OR (l.admin_binding IS NOT NULL AND (b.id IS NULL OR b.revoked_at IS NOT NULL)),
 l.project,l.environment,l.node,l.object_id
 FROM delegation_limits l LEFT JOIN role_bindings b ON b.id=l.admin_binding AND b.member_id=l.member_id AND b.space_id=l.space_id
 WHERE l.space_id=? AND l.member_id=?`, a.space.ID, a.member.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	now := s.bus.Now().UnixMilli()
	active := map[string]delegationStatus{}
	rank := map[string]int{"revoked": 1, "expired": 2, "version": 3, "future": 4, "limited": 5, "current": 6}
	for rows.Next() {
		var id string
		var v, from, until int64
		var revoked bool
		var scope api.Scope
		if err := rows.Scan(&id, &v, &from, &until, &revoked, &scope.Project, &scope.Environment, &scope.Node, &scope.Object); err != nil {
			return nil, err
		}
		status := "current"
		switch {
		case revoked:
			status = "revoked"
		case until != 0 && until <= now:
			status = "expired"
		case v != s.catalog.byID[id].Version:
			status = "version"
		case from > now:
			status = "future"
		case scope != domain.Whole || until != 0:
			status = "limited"
		}
		old := active[id]
		if rank[status] > rank[old.state] || rank[status] == rank[old.state] && v > old.version {
			active[id] = delegationStatus{state: status, version: v}
		}
	}
	return active, rows.Err()
}

// A designer can define roles with a restricted delegation. Binding still
// checks the full tuple and interval, and writes always repeat validation.
func (s *Service) availablePermissions(ctx context.Context, tx *sql.Tx, a identity) ([]api.AvailablePermission, error) {
	status, err := s.delegationStatus(ctx, tx, a)
	if err != nil {
		return nil, err
	}
	out := make([]api.AvailablePermission, 0, len(s.catalog.ids))
	current := map[string]bool{}
	for _, id := range s.catalog.ids {
		on, err := s.enabled(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		limit := status[id]
		if limit.state == "" {
			limit.state = "missing"
		}
		out = append(out, api.AvailablePermission{Permission: s.catalog.byID[id], Enabled: on, Delegation: limit.state, LimitVersion: limit.version})
		current[id] = on && (limit.state == "current" || limit.state == "limited")
	}
	for i := range out {
		p := &out[i]
		var visit func(string)
		visit = func(id string) {
			if !current[id] && !slices.Contains(p.BlockedBy, id) {
				p.BlockedBy = append(p.BlockedBy, id)
			}
			for _, dependency := range s.catalog.byID[id].Requires {
				visit(dependency)
			}
		}
		for _, dep := range p.Requires {
			visit(dep)
		}
		p.Assignable = current[p.ID] && len(p.BlockedBy) == 0
	}
	return out, nil
}

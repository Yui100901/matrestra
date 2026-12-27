package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

func (s *Service) registerObjects(id string, p module.ObjectProvider) error {
	if _, ok := s.objects[id]; ok || p.List == nil {
		return ErrInvalid
	}
	// A module cannot register a route under a weaker point, a point of
	// another module or one intended for a different policy.
	valid := func(point, policy string) bool {
		permission, ok := s.catalog.byID[point]
		return ok && owner(point) == id && permission.Scope == "object" && permission.Policy == policy
	}
	if !valid(p.Read, "ordinary") {
		return ErrInvalid
	}
	if p.ScopeOnly {
		if p.Apply != nil || p.Deploy != "" || p.Operate != "" || p.Reviews != nil {
			return ErrInvalid
		}
		s.objects[id] = p
		return nil
	}
	if p.Apply == nil || !valid(p.Deploy, "test") || !valid(p.Operate, "licensed") {
		return ErrInvalid
	}
	if v := p.Reviews; v != nil {
		if !valid(v.Request, "request") || !valid(v.Approve, "approve") || !valid(v.Execute, "execute") || v.Create == nil || v.Load == nil || v.Advance == nil {
			return ErrInvalid
		}
	}
	s.objects[id] = p
	return nil
}

func (s *Service) HasObjects() bool {
	for _, p := range s.objects {
		if !p.ScopeOnly {
			return true
		}
	}
	return false
}

// grantsForObject obtains candidates in a single transaction, never cached
// between calls. Each row is one permission at one revision of one binding.
func (s *Service) grantsForObject(ctx context.Context, tx *sql.Tx, a identity, point string) ([]api.Source, error) {
	return s.grantCandidates(ctx, tx, a, point, "object", false)
}

// Match the declared scope before loading binding revisions. Space grants
// must also be filtered to domain.Whole by the caller. Only grantState
// includes scheduled bindings and checks both time bounds on each use.
// Account hints and object filters must never see a future grant.
func (s *Service) grantCandidates(ctx context.Context, tx *sql.Tx, a identity, point, scope string, includeScheduled bool) ([]api.Source, error) {
	p, ok := s.catalog.byID[point]
	if !ok || p.Scope != scope || a.mustChange {
		return nil, ErrDenied
	}
	if enabled, err := s.enabled(ctx, tx, point); err != nil {
		return nil, err
	} else if !enabled {
		return nil, ErrDenied
	}
	now := s.bus.Now().UnixMilli()
	rows, err := tx.QueryContext(ctx, `SELECT b.id,coalesce(b.group_id,''),m.revision,b.revision,r.id,r.revision,b.starts_at,b.ends_at,
 sc.project,sc.environment,sc.node,sc.object_id
 FROM role_bindings b JOIN roles r ON r.id=b.role_id AND r.space_id=b.space_id
 JOIN memberships m ON m.space_id=b.space_id AND m.id=b.member_id AND m.enabled=1
 JOIN role_permissions p ON p.role_id=r.id AND p.revision=r.revision
 JOIN binding_scopes sc ON sc.binding_id=b.id
 WHERE b.space_id=? AND b.member_id=? AND p.permission=? AND p.capability_version=?
 AND r.state='active' AND b.revoked_at IS NULL AND (? OR b.starts_at<=?) AND (b.ends_at=0 OR b.ends_at>?)
 ORDER BY b.id,sc.project,sc.environment,sc.node,sc.object_id`, a.space.ID, a.member.ID, point, p.Version, includeScheduled, now, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var grants []api.Source
	checked := map[string]bool{}
	for rows.Next() {
		g := api.Source{Permission: point, Version: p.Version}
		if err := rows.Scan(&g.BindingID, &g.GroupID, &g.MemberRevision, &g.BindingRevision, &g.RoleID, &g.RoleRevision, &g.StartsAt, &g.EndsAt,
			&g.Scope.Project, &g.Scope.Environment, &g.Scope.Node, &g.Scope.Object); err != nil {
			return nil, err
		}
		if len(p.Requires) > 0 {
			active, known := checked[g.RoleID]
			if !known {
				versions, err := storedPoints(ctx, tx, g.RoleID, g.RoleRevision)
				if err != nil {
					return nil, err
				}
				active = s.catalog.currentPoint(versions, point)
				checked[g.RoleID] = active
			}
			if !active {
				continue
			}
		}
		grants = append(grants, g)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(grants) == 0 {
		return nil, ErrDenied
	}
	return grants, nil
}

func (s *Service) match(grants []api.Source, t module.Target) []api.Source {
	var matched []api.Source
	now := s.bus.Now().UnixMilli()
	for _, g := range grants {
		if domain.Active(now, g.StartsAt, g.EndsAt) && domain.Covers(g.Scope, t.Scope) {
			matched = append(matched, g)
		}
	}
	return matched
}

// resolveObjects loads provider-owned, concrete tuples only after checking
// module admission. Reject the whole result if a provider breaks isolation.
func resolveObjects(ctx context.Context, tx *sql.Tx, p module.ObjectProvider, space string) ([]module.Target, error) {
	list, err := p.List(ctx, tx, space)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, t := range list {
		if t.Space != space || !domain.Valid(t.Scope, false) || !domain.Identifier(t.ID) || seen[t.ID] || t.Revision < 1 {
			return nil, ErrDenied
		}
		seen[t.ID] = true
	}
	return list, nil
}

// Both read-only capability queries and real actions use this policy.
// Independent approval is an additional check on an individual review.
func allowsTarget(policy string, p module.ObjectProvider, t module.Target) bool {
	switch policy {
	case "ordinary":
		return true
	case "test":
		return t.TriggerAllowed && t.Scope.Environment == "test"
	case "request", "approve", "execute":
		return t.Scope.Environment == "production" && t.TriggerAllowed && p.Reviews != nil && (!p.Reviews.RequiresLicense || t.Licensed)
	case "licensed":
		return t.TriggerAllowed && t.Licensed
	}
	return false
}

// target checks the permission selected by the server-side adapter. It never
// accepts a client-provided scope, capability, license or trigger decision.
func (s *Service) target(ctx context.Context, tx *sql.Tx, a identity, ref api.ObjectRef, point string) (module.Target, []api.Source, error) {
	var zero module.Target
	p, ok := s.objects[ref.Module]
	if !ok || p.ScopeOnly || owner(point) != ref.Module {
		return zero, nil, ErrDenied
	}
	grants, err := s.grantsForObject(ctx, tx, a, point)
	if err != nil {
		return zero, nil, err
	}
	list, err := resolveObjects(ctx, tx, p, a.space.ID)
	if err != nil {
		return zero, nil, err
	}
	for _, t := range list {
		if t.ID != ref.ID {
			continue
		}
		if !allowsTarget(s.catalog.byID[point].Policy, p, t) {
			return zero, nil, ErrDenied
		}
		if sources := s.match(grants, t); len(sources) > 0 {
			return t, sources, nil
		}
	}
	return zero, nil, ErrDenied
}

// All collection operations filter before projecting, counting or exporting.
func (s *Service) visible(ctx context.Context, in api.ObjectQuery, action string) ([]api.VisibleObject, error) {
	out := []api.VisibleObject{}
	err := s.run(ctx, action, "", func(ctx context.Context, tx *sql.Tx, a identity) error {
		p, ok := s.objects[in.Module]
		if !ok || p.ScopeOnly {
			return ErrDenied
		}
		grants, err := s.grantsForObject(ctx, tx, a, p.Read)
		if err != nil {
			return err
		}
		list, err := resolveObjects(ctx, tx, p, a.space.ID)
		if err != nil {
			return err
		}
		for _, t := range list {
			if sources := s.match(grants, t); len(sources) > 0 {
				out = append(out, api.VisibleObject{Object: t.Object, Sources: sources})
			}
		}
		if action == "objects.export" {
			return s.bus.Audit(ctx, tx, a.trace(in.Module), action, "ok")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Service) Objects(ctx context.Context, in api.ObjectQuery) ([]api.VisibleObject, error) {
	return s.visible(ctx, in, "objects.list")
}
func (s *Service) ObjectCount(ctx context.Context, in api.ObjectQuery) (api.ObjectCount, error) {
	list, err := s.visible(ctx, in, "objects.count")
	return api.ObjectCount{Count: len(list)}, err
}
func (s *Service) ExportObjects(ctx context.Context, in api.ObjectQuery) ([]api.Object, error) {
	list, err := s.visible(ctx, in, "objects.export")
	if err != nil {
		return nil, err
	}
	out := make([]api.Object, len(list))
	for i, obj := range list {
		out[i] = obj.Object
	}
	return out, nil
}
func (s *Service) Object(ctx context.Context, in api.ObjectRef) (api.VisibleObject, error) {
	var out api.VisibleObject
	err := s.run(ctx, "objects.detail", "", func(ctx context.Context, tx *sql.Tx, a identity) error {
		t, sources, err := s.target(ctx, tx, a, in, s.objects[in.Module].Read)
		if err != nil {
			return err
		}
		out = api.VisibleObject{Object: t.Object, Sources: sources}
		return nil
	})
	if err != nil {
		return api.VisibleObject{}, err
	}
	return out, nil
}

// Reconstitute the original membership from a durable instruction. Never
// infer a principal from a handle or use the worker's own authority.
func liveMember(ctx context.Context, tx *sql.Tx, space, member string) (identity, error) {
	a := identity{space: api.Space{ID: space}, member: api.Member{ID: member}}
	m, err := targetMember(ctx, tx, a, member)
	if err != nil {
		return identity{}, err
	}
	if !m.enabled || m.mustChange {
		return identity{}, ErrDenied
	}
	a.principal, a.person, a.member.Kind = m.principal, m.person, m.kind
	a.member.Revision, a.epoch = m.revision, m.epoch
	return a, nil
}

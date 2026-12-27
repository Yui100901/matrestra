package app

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

// Do not label unrelated provider objects whose raw ID happens to match.
// Only the viewer's own node rights supply names, also in member previews.
func nodeLabel(id string, p module.ObjectProvider, t module.Target, nodes map[string]module.Target) string {
	node, ok := nodes[t.ID]
	if !ok || node.Space != t.Space || node.Object != t.Object || t.Scope.Node != t.ID {
		return ""
	}
	if id == "nodes" || p.Source == "nodes" ||
		id == "catalog" && t.ProjectionOwner == "nodes" && t.ProjectionKind == node.Scope.Environment {
		return node.DisplayName
	}
	return ""
}

// A delegation envelope is not permission to read names. Resolve the
// enumerator's own read scope for the viewer, never the previewed member.
// Keep the name on its concrete tuple so coincident IDs cannot cross owners.
func (s *Service) labeler(ctx context.Context, tx *sql.Tx, viewer identity, id string, p module.ObjectProvider, nodes map[string]module.Target) (func(module.Target) string, error) {
	if id == "nodes" || p.Source == "nodes" {
		return func(t module.Target) string { return nodeLabel(id, p, t, nodes) }, nil
	}
	if p.Source != "" {
		p = s.objects[p.Source]
	}
	allow, err := s.scopeFilterFor(ctx, tx, viewer, p.Read)
	if err != nil && !errors.Is(err, ErrDenied) {
		return nil, err
	}
	return func(t module.Target) string {
		if id == "catalog" && t.ProjectionOwner == "nodes" {
			return nodeLabel(id, p, t, nodes)
		}
		if t.DisplayName != "" && allow != nil && allow(t.Scope) {
			return t.DisplayName
		}
		return ""
	}, nil
}

// grantTargets is a list of candidates for the scope picker. A suggestion
// is not a grant: the actual mutation verifies every point and the entire
// interval, including when multiple dimensions are selected.
func (s *Service) grantTargets(ctx context.Context, tx *sql.Tx, a identity) ([]api.PermissionTarget, error) {
	out := []api.PermissionTarget{}
	nodes, err := s.visibleNodes(ctx, tx, a, "nodes")
	if err != nil {
		return nil, err
	}
	// Load a consistent set of delegation envelopes once. Do not query
	// SQLite again per resource and permission while holding the writer.
	now := s.bus.Now().UnixMilli()
	rows, err := tx.QueryContext(ctx, `SELECT l.permission,l.capability_version,l.project,l.environment,l.node,l.object_id
 FROM delegation_limits l LEFT JOIN role_bindings b ON b.id=l.admin_binding
 WHERE l.space_id=? AND l.member_id=? AND l.revoked_at IS NULL
 AND (l.admin_binding IS NULL OR (b.member_id=l.member_id AND b.revoked_at IS NULL))
 AND l.starts_at<=? AND (l.ends_at=0 OR l.ends_at>?)`, a.space.ID, a.member.ID, now, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	limits := map[string]map[api.Scope]bool{}
	for rows.Next() {
		var id string
		var version int64
		var sc api.Scope
		if err := rows.Scan(&id, &version, &sc.Project, &sc.Environment, &sc.Node, &sc.Object); err != nil {
			return nil, err
		}
		point := s.catalog.byID[id]
		if point.Scope != "object" || point.Version != version {
			continue
		}
		mod := owner(id)
		if limits[mod] == nil {
			limits[mod] = map[api.Scope]bool{}
		}
		limits[mod][sc] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, id := range slices.Sorted(maps.Keys(s.objects)) {
		p := s.objects[id]
		on, err := s.enabled(ctx, tx, p.Read)
		if err != nil {
			return nil, err
		}
		if !on || len(limits[id]) == 0 {
			continue
		}
		list, err := resolveObjects(ctx, tx, p, a.space.ID)
		if err != nil {
			return nil, err
		}
		label, err := s.labeler(ctx, tx, a, id, p, nodes)
		if err != nil {
			return nil, err
		}
		for _, t := range list {
			for limit := range limits[id] {
				if !domain.Covers(limit, t.Scope) {
					continue
				}
				out = append(out, api.PermissionTarget{Module: id, Object: t.Object, Name: label(t)})
				break
			}
		}
	}
	return out, nil
}

func (s *Service) Capabilities(ctx context.Context) (api.Capabilities, error) {
	var out api.Capabilities
	err := s.view(ctx, "capabilities.read", "", func(ctx context.Context, tx *sql.Tx, a identity) error {
		var err error
		out, err = s.capabilities(ctx, tx, a, nil, false)
		return err
	})
	if err != nil {
		return api.Capabilities{}, err
	}
	return out, nil
}

// A member lookup needs both directory access and authority to inspect
// effective permissions. Without the directory the separate read point
// permits only self-inspection, including in resource-first queries.
func (s *Service) EffectivePermissions(ctx context.Context, in api.PermissionQuery) ([]api.Capabilities, error) {
	out := []api.Capabilities{}
	err := s.run(ctx, "permissions.preview", "", func(ctx context.Context, tx *sql.Tx, a identity) error {
		points, err := s.permissions(ctx, tx, a)
		if err != nil {
			return err
		}
		directory := slices.Contains(points, "iam.members")
		manage := directory && slices.Contains(points, "iam.bindings")
		if !manage && !slices.Contains(points, "iam.effective_read") {
			return ErrDenied
		}
		if in.MemberID == "" && in.Target == nil {
			return ErrInvalid
		}
		if !directory {
			if in.MemberID != "" && in.MemberID != a.member.ID {
				return ErrDenied
			}
			in.MemberID = a.member.ID
		}
		var targets []api.PermissionTarget
		if manage {
			targets, err = s.grantTargets(ctx, tx, a)
		} else {
			targets, err = s.inspectionTargets(ctx, tx, a)
		}
		if err != nil {
			return err
		}
		filter := map[api.ObjectRef]string{}
		for _, t := range targets {
			ref := api.ObjectRef{Module: t.Module, ID: t.ID}
			if in.Target == nil || ref == *in.Target {
				filter[ref] = t.Name
			}
		}
		if in.Target != nil && len(filter) == 0 {
			return ErrDenied
		}
		members := []string{in.MemberID}
		if in.MemberID == "" {
			members = nil
			rows, err := tx.QueryContext(ctx, `SELECT m.id FROM memberships m JOIN principals p ON p.id=m.principal_id
    WHERE m.space_id=? AND m.enabled=1 AND p.enabled=1 AND p.must_change=0 ORDER BY m.id`, a.space.ID)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var id string
				if err := rows.Scan(&id); err != nil {
					return err
				}
				members = append(members, id)
			}
			if err := rows.Err(); err != nil {
				return err
			}
		}
		for _, member := range members {
			actor, err := liveMember(ctx, tx, a.space.ID, member)
			if err != nil {
				return err
			}
			actor.revision = a.revision
			c, err := s.capabilities(ctx, tx, actor, filter, in.Target != nil)
			if err != nil {
				return err
			}
			if in.MemberID != "" || len(c.Objects) > 0 {
				out = append(out, c)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Service) capabilities(ctx context.Context, tx *sql.Tx, a identity, filter map[api.ObjectRef]string, objectOnly bool) (api.Capabilities, error) {
	out := api.Capabilities{MemberID: a.member.ID, Revision: a.revision, Permissions: []string{}, Objects: []api.ObjectActions{}}
	var nodes map[string]module.Target
	if filter == nil {
		var err error
		nodes, err = s.visibleNodes(ctx, tx, a, "nodes")
		if err != nil {
			return out, err
		}
	}
	if !objectOnly {
		points, until, err := s.whole(ctx, tx, a, "")
		if err != nil {
			return out, err
		}
		out.Permissions = points
		out.SpaceValidUntil = until
	}
	for _, id := range slices.Sorted(maps.Keys(s.objects)) {
		p := s.objects[id]
		grants := map[string][]api.Source{}
		for _, point := range s.catalog.ids {
			if owner(point) != id || s.catalog.byID[point].Scope != "object" {
				continue
			}
			sources, err := s.grantsForObject(ctx, tx, a, point)
			if errors.Is(err, ErrDenied) {
				continue
			}
			if err != nil {
				return out, err
			}
			grants[point] = sources
		}
		if len(grants) == 0 {
			continue
		}
		list, err := resolveObjects(ctx, tx, p, a.space.ID)
		if err != nil {
			return out, err
		}
		var label func(module.Target) string
		if filter == nil {
			label, err = s.labeler(ctx, tx, a, id, p, nodes)
			if err != nil {
				return out, err
			}
		}
		for _, t := range list {
			name, ok := filter[api.ObjectRef{Module: id, ID: t.ID}]
			if filter != nil && !ok {
				continue
			}
			actions := s.objectActions(id, p, t, grants, a)
			if filter == nil {
				name = label(t)
			}
			actions.Name = name
			if len(actions.Sources) > 0 {
				out.Objects = append(out.Objects, actions)
			}
		}
	}
	visible := make(map[string]bool)
	for _, id := range out.Permissions {
		visible[id] = true
	}
	for _, obj := range out.Objects {
		for _, source := range obj.Sources {
			visible[source.Permission] = true
		}
	}
	out.Labels = make([]api.PermissionLabel, 0, len(visible))
	for _, id := range slices.Sorted(maps.Keys(visible)) {
		out.Labels = append(out.Labels, api.PermissionLabel{ID: id, Label: s.catalog.byID[id].Label})
	}
	return out, nil
}

func (s *Service) objectActions(id string, p module.ObjectProvider, t module.Target, grants map[string][]api.Source, a identity) api.ObjectActions {
	item := api.ObjectActions{PermissionTarget: api.PermissionTarget{Module: id, Object: t.Object}, Actions: []string{}, Conditional: []string{}}
	for _, point := range s.catalog.ids {
		policy := s.catalog.byID[point].Policy
		sources := s.match(grants[point], t)
		if len(sources) == 0 || !allowsTarget(policy, p, t) {
			continue
		}
		switch policy {
		case "request", "approve", "execute":
			if a.person == "" || a.member.Kind != "person" {
				continue
			}
			if policy == "request" && len(s.match(grants[p.Reviews.Execute], t)) == 0 {
				continue
			}
			// A particular request still needs independent approval and a
			// one-time live review. Never advertise it as executable outright.
			if policy == "request" {
				item.Actions = append(item.Actions, point)
			} else {
				item.Conditional = append(item.Conditional, point)
			}
		default:
			item.Actions = append(item.Actions, point)
		}
		item.Sources = append(item.Sources, sources...)
	}
	return item
}

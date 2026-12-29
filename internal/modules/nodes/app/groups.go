package app

import (
	"cmp"
	"context"
	"database/sql"
	"slices"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/modules/nodes/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// A group is a single target. Never present a filtered subset as the whole
// group or let an editor overwrite memberships they cannot manage.
func groups(ctx context.Context, tx *sql.Tx, space, id string, allow access.Filter) ([]api.NodeGroup, error) {
	rows, err := tx.QueryContext(ctx, `SELECT g.id,g.name,g.revision,g.servers,g.description,
 coalesce(m.node_id,''),coalesce(m.scene_role,''),coalesce(n.revision,0),coalesce(t.kind,'')
 FROM node_groups g LEFT JOIN node_members m ON m.space_id=g.space_id AND m.group_id=g.id
 LEFT JOIN node_instances n ON n.space_id=m.space_id AND n.id=m.node_id AND n.retired=0
 LEFT JOIN node_types t ON t.space_id=n.space_id AND t.id=n.type_id
 WHERE g.space_id=? AND g.retired=0 AND (?='' OR g.id=?) ORDER BY g.name,g.id,m.node_id`, space, id, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []api.NodeGroup{}
	var prev api.NodeGroup
	visible := false
	for rows.Next() {
		var g api.NodeGroup
		var m api.NodePlacement
		var kind string
		if err := rows.Scan(&g.ID, &g.Name, &g.Revision, &g.Servers, &g.Description, &m.ID, &m.SceneRole, &m.Revision, &kind); err != nil {
			return nil, err
		}
		if g.ID != prev.ID {
			if visible {
				out = append(out, prev)
			}
			prev = g
			prev.Members = []api.NodePlacement{}
			visible = true
		}
		if m.ID != "" {
			if kind == "" || !allow(contract.Scope(api.Node{ID: m.ID, Kind: kind})) {
				visible = false
			}
			prev.Members = append(prev.Members, m)
		}
	}
	if visible {
		out = append(out, prev)
	}
	return out, rows.Err()
}

func (s *Service) VisibleGroups(ctx context.Context, tx *sql.Tx, a access.Subject) ([]api.NodeGroup, error) {
	if err := s.Check(ctx, tx, "nodes.groups"); err != nil {
		if err != access.ErrDenied {
			return nil, err
		}
		if err := s.Check(ctx, tx, "nodes.approve"); err != nil {
			return nil, err
		}
	}
	allow, err := s.ScopeFilter(ctx, tx, "nodes.read")
	if err != nil {
		return nil, err
	}
	return groups(ctx, tx, a.Space, "", allow)
}

func (s *Service) Groups(ctx context.Context) ([]api.NodeGroup, error) {
	var out []api.NodeGroup
	err := s.LocalRead(ctx, "nodes.groups.list", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		out, err = s.VisibleGroups(ctx, tx, a)
		return err
	})
	return out, err
}

func group(ctx context.Context, tx *sql.Tx, space, id string, allow access.Filter) (api.NodeGroup, error) {
	if id == "" {
		return api.NodeGroup{}, access.ErrInvalid
	}
	list, err := groups(ctx, tx, space, id, allow)
	if err != nil {
		return api.NodeGroup{}, err
	}
	if len(list) != 1 {
		return api.NodeGroup{}, access.ErrDenied
	}
	return list[0], nil
}

func canonical(g api.NodeGroup) api.NodeGroup {
	if g.Description != nil {
		d := strings.TrimSpace(*g.Description)
		g.Description = nil
		if d != "" {
			g.Description = &d
		}
	}
	g.Members = slices.Clone(g.Members)
	slices.SortFunc(g.Members, func(a, b api.NodePlacement) int { return cmp.Compare(a.ID, b.ID) })
	return g
}

func sameDescription(a, b api.NodeGroup) bool {
	return a.Description == b.Description || a.Description != nil && b.Description != nil && *a.Description == *b.Description
}

func sameGroup(a, b api.NodeGroup) bool {
	return a.ID == b.ID && a.Revision == b.Revision && a.Name == b.Name && a.Retired == b.Retired &&
		sameDescription(a, b) && slices.Equal(a.Members, b.Members)
}

func targets(ctx context.Context, tx *sql.Tx, space string, g api.NodeGroup, allow access.Filter) ([]string, error) {
	return checkTargets(g, allow, func(id string) (api.NodeDetail, error) {
		return Resolve(ctx, tx, space, id)
	})
}

// Use identical membership, scope, revision and risk checks for a single
// group and for an inbox containing many groups.
func checkTargets(g api.NodeGroup, allow access.Filter, resolve func(string) (api.NodeDetail, error)) ([]string, error) {
	high := []string{}
	for i, m := range g.Members {
		if m.ID == "" || i > 0 && m.ID == g.Members[i-1].ID || m.SceneRole != "" && !domain.Name(m.SceneRole) {
			return nil, access.ErrInvalid
		}
		v, err := resolve(m.ID)
		if err != nil {
			return nil, err
		}
		if !allow(contract.Scope(v.Node)) {
			return nil, access.ErrDenied
		}
		if g.Servers && v.Kind != "server" {
			return nil, access.ErrInvalid
		}
		if m.Revision != v.Revision {
			return nil, access.ErrConflict
		}
		if slices.ContainsFunc(v.Schema.Actions, func(a api.ActionSpec) bool { return a.Risk == "high" }) {
			high = append(high, m.ID)
		}
	}
	return high, nil
}

func (s *Service) impact(ctx context.Context, tx *sql.Tx, a access.Subject, g api.NodeGroup) (api.NodeGroupImpact, error) {
	v := api.NodeGroupImpact{Added: []string{}, Removed: []string{}, Reassigned: []string{}, Next: canonical(g)}
	if !domain.Name(g.Name) || g.Description != nil && !validDescription(*g.Description) ||
		g.Members == nil || len(g.Members) > 500 || g.Retired && len(g.Members) > 0 {
		return v, access.ErrInvalid
	}
	allow, err := s.ScopeFilter(ctx, tx, "nodes.manage")
	if err != nil {
		return v, err
	}
	previous := map[string]string{}
	if g.ID == "" {
		if g.Revision != 0 || g.Retired {
			return v, access.ErrInvalid
		}
	} else {
		current, err := group(ctx, tx, a.Space, g.ID, allow)
		if err != nil {
			return v, err
		}
		// Older clients can update memberships without knowing this field.
		// Pass an explicit empty string to clear an existing description.
		if g.Description == nil {
			v.Next.Description = current.Description
		}
		if current.Servers != g.Servers || current.Revision != g.Revision ||
			g.Retired && (current.Name != g.Name || !sameDescription(current, v.Next)) || sameGroup(current, v.Next) {
			return v, access.ErrConflict
		}
		v.Current = &current
		for _, m := range current.Members {
			previous[m.ID] = m.SceneRole
		}
	}
	v.HighRisk, err = targets(ctx, tx, a.Space, v.Next, allow)
	if err != nil {
		return v, err
	}
	for _, m := range v.Next.Members {
		if role, ok := previous[m.ID]; !ok {
			v.Added = append(v.Added, m.ID)
		} else if role != m.SceneRole {
			v.Reassigned = append(v.Reassigned, m.ID)
		}
		delete(previous, m.ID)
	}
	for id := range previous {
		v.Removed = append(v.Removed, id)
	}
	slices.Sort(v.Removed)
	v.RequiresConfirmation = v.Next.Retired || len(v.Added)+len(v.Removed)+len(v.Reassigned) > 0
	v.Next.Revision++
	return v, nil
}

func (s *Service) GroupPreview(ctx context.Context, g api.NodeGroup) (api.NodeGroupImpact, error) {
	var out api.NodeGroupImpact
	err := s.Run(ctx, "nodes.groups.preview", "nodes.groups", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		x, err := s.impact(ctx, tx, a, g)
		if err == nil {
			out = x
		}
		return err
	})
	return out, err
}

// Bind a supplied creation key to both the review and write. Older clients
// without a key get a random id only after any ticket has been consumed.
func (s *Service) groupChange(ctx context.Context, tx *sql.Tx, a access.Subject, g api.NodeGroup, requestID string) (api.NodeGroupImpact, error) {
	x, err := s.impact(ctx, tx, a, g)
	if err != nil || requestID == "" {
		return x, err
	}
	if g.ID != "" {
		return x, access.ErrInvalid
	}
	x.Next.ID, err = access.CreationID(a, "nodes.groups.save", requestID)
	return x, err
}

func (s *Service) GroupReview(ctx context.Context, in api.NodeGroupReview) (api.Ticket, error) {
	return s.Acknowledge(ctx, "nodes.groups.save", "nodes.groups", func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		return s.groupChange(ctx, tx, a, in.Group, in.RequestID)
	})
}
func (s *Service) GroupSave(ctx context.Context, in api.SaveNodeGroup) (api.NodeGroup, error) {
	var out api.NodeGroup
	err := s.Run(ctx, "nodes.groups.save", "nodes.groups", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		x, err := s.groupChange(ctx, tx, a, in.Group, in.RequestID)
		if err != nil {
			return err
		}
		if x.RequiresConfirmation || in.Token != "" {
			if err := s.ConsumeImpact(ctx, tx, in.Token, "nodes.groups.save", x); err != nil {
				return err
			}
		}
		g := x.Next
		var res sql.Result
		if x.Current == nil {
			if g.ID == "" {
				g.ID, err = access.CreationID(a, "nodes.groups.save", "")
				if err != nil {
					return err
				}
			}
			res, err = tx.ExecContext(ctx, `INSERT INTO node_groups(space_id,id,name,revision,retired,servers,description)
 VALUES(?,?,?,1,0,?,?) ON CONFLICT(space_id,id) DO NOTHING`, a.Space, g.ID, g.Name, g.Servers, g.Description)
		} else {
			res, err = tx.ExecContext(ctx, `UPDATE node_groups SET name=?,revision=?,retired=?,description=?
 WHERE space_id=? AND id=? AND revision=? AND retired=0`, g.Name, g.Revision, g.Retired, g.Description, a.Space, g.ID, x.Current.Revision)
		}
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return access.ErrConflict
		}
		// Unchanged placements retain their original revision. Removing a
		// node or assigning another role ends its previous authorization.
		for _, id := range x.Removed {
			if _, err := tx.ExecContext(ctx, "DELETE FROM node_members WHERE space_id=? AND group_id=? AND node_id=?", a.Space, g.ID, id); err != nil {
				return err
			}
		}
		if len(x.Added)+len(x.Reassigned) > 0 {
			for _, m := range g.Members {
				if _, err := tx.ExecContext(ctx, `INSERT INTO node_members(space_id,group_id,node_id,scene_role,placement_revision)
 VALUES(?,?,?,?,?) ON CONFLICT(space_id,group_id,node_id) DO UPDATE SET
 scene_role=excluded.scene_role,placement_revision=excluded.placement_revision
 WHERE node_members.scene_role<>excluded.scene_role`, a.Space, g.ID, m.ID, m.SceneRole, g.Revision); err != nil {
					return err
				}
			}
		}
		out = g
		return s.Audit(ctx, tx, a, "nodes.groups.save", g.ID)
	})
	if err != nil {
		return api.NodeGroup{}, err
	}
	return out, nil
}

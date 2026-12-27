package app

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Yui100901/matrestra/api"
)

func readRole(ctx context.Context, tx *sql.Tx, space, id string) (api.Role, error) {
	r := api.Role{ID: id, Permissions: []string{}}
	err := tx.QueryRowContext(ctx, "SELECT name,coalesce(builtin,''),state,revision FROM roles WHERE space_id=? AND id=?", space, id).Scan(&r.Name, &r.Builtin, &r.State, &r.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		return api.Role{}, ErrDenied
	}
	if err != nil {
		return api.Role{}, err
	}
	rows, err := tx.QueryContext(ctx, "SELECT permission FROM role_permissions WHERE role_id=? AND revision=? ORDER BY permission", r.ID, r.Revision)
	if err != nil {
		return api.Role{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return api.Role{}, err
		}
		r.Permissions = append(r.Permissions, name)
	}
	return r, rows.Err()
}

func readBindings(ctx context.Context, tx *sql.Tx, space, role string) ([]api.Binding, error) {
	return bindingsFor(ctx, tx, space, role, "")
}

func bindingsFor(ctx context.Context, tx *sql.Tx, space, role, member string) ([]api.Binding, error) {
	rows, err := tx.QueryContext(ctx, `SELECT b.id,coalesce(b.group_id,''),b.member_id,b.role_id,r.revision,b.revision,b.starts_at,b.ends_at,b.revoked_at IS NOT NULL,
  sc.project,sc.environment,sc.node,sc.object_id FROM role_bindings b JOIN roles r ON r.id=b.role_id
  JOIN binding_scopes sc ON sc.binding_id=b.id
  WHERE b.space_id=? AND r.space_id=b.space_id AND (?='' OR b.role_id=?) AND (?='' OR b.member_id=?)
  ORDER BY b.id,sc.project,sc.environment,sc.node,sc.object_id`, space, role, role, member, member)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []api.Binding{}
	for rows.Next() {
		var b api.Binding
		var sc api.Scope
		if err := rows.Scan(&b.ID, &b.GroupID, &b.MemberID, &b.RoleID, &b.RoleRevision, &b.Revision, &b.StartsAt, &b.EndsAt, &b.Revoked,
			&sc.Project, &sc.Environment, &sc.Node, &sc.Object); err != nil {
			return nil, err
		}
		if len(list) == 0 || list[len(list)-1].ID != b.ID {
			list = append(list, b)
		}
		last := &list[len(list)-1]
		last.Scopes = append(last.Scopes, sc)
	}
	return list, rows.Err()
}

func readLimits(ctx context.Context, tx *sql.Tx, space, member string) ([]api.Limit, error) {
	rows, err := tx.QueryContext(ctx, `SELECT l.id,l.member_id,l.permission,l.capability_version,l.revision,l.starts_at,l.ends_at,l.admin_binding IS NOT NULL,
  l.revoked_at IS NOT NULL OR (l.admin_binding IS NOT NULL AND (b.id IS NULL OR b.revoked_at IS NOT NULL)),
  l.project,l.environment,l.node,l.object_id FROM delegation_limits l
  LEFT JOIN role_bindings b ON b.id=l.admin_binding AND b.member_id=l.member_id AND b.space_id=l.space_id
  WHERE l.space_id=? AND (?='' OR l.member_id=?) ORDER BY l.member_id,l.permission,l.id`, space, member, member)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []api.Limit{}
	for rows.Next() {
		var l api.Limit
		sc := &l.Scope
		if err := rows.Scan(&l.ID, &l.MemberID, &l.Permission, &l.Version, &l.Revision, &l.StartsAt, &l.EndsAt, &l.Automatic,
			&l.Revoked, &sc.Project, &sc.Environment, &sc.Node, &sc.Object); err != nil {
			return nil, err
		}
		list = append(list, l)
	}
	return list, rows.Err()
}

func (s *Service) Authorization(ctx context.Context) (api.Authorization, error) {
	var out api.Authorization
	err := s.run(ctx, "authorization.read", "iam.roles", func(ctx context.Context, tx *sql.Tx, a identity) error {
		out.Revision = a.revision
		var err error
		out.Permissions, err = s.availablePermissions(ctx, tx, a)
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, "SELECT id FROM roles WHERE space_id=? ORDER BY builtin IS NULL,name", a.space.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return err
			}
			r, err := readRole(ctx, tx, a.space.ID, id)
			if err != nil {
				return err
			}
			out.Roles = append(out.Roles, r)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		out.Targets = []api.PermissionTarget{}
		out.Groups = []api.GrantGroup{}
		out.Bindings = []api.Binding{}
		if err := s.authorize(ctx, tx, a, "iam.bindings"); err == nil {
			out.Targets, err = s.grantTargets(ctx, tx, a)
			if err != nil {
				return err
			}
			out.Groups, err = readGroups(ctx, tx, a.space.ID)
			if err != nil {
				return err
			}
			out.Bindings, err = readBindings(ctx, tx, a.space.ID, "")
			if err != nil {
				return err
			}
		} else if !errors.Is(err, ErrDenied) {
			return err
		}
		member := a.member.ID
		if err := s.authorize(ctx, tx, a, "iam.delegation"); err == nil {
			member = ""
		} else if !errors.Is(err, ErrDenied) {
			return err
		}
		out.Limits, err = readLimits(ctx, tx, a.space.ID, member)
		return err
	})
	if err != nil {
		return api.Authorization{}, err
	}
	return out, nil
}

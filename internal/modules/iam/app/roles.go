package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"slices"

	"github.com/Yui100901/matrestra/api"
)

func customName(value string) bool {
	if !name(value) || value == rootName {
		return false
	}
	for _, reserved := range duties {
		if value == reserved {
			return false
		}
	}
	return true
}

func (s *Service) validatePoints(ctx context.Context, tx *sql.Tx, a identity, points []string) error {
	if points == nil || !s.catalog.complete(points) {
		return ErrInvalid
	}
	for _, id := range points {
		if ok, err := s.enabled(ctx, tx, id); err != nil {
			return err
		} else if !ok {
			return ErrDenied
		}
		// A limited role designer may prepare definitions. Binding those
		// definitions requires a second check against the exact target.
		if err := s.within(ctx, tx, a, id, nil, 0, 0); err != nil {
			return err
		}
	}
	return nil
}

func storedPoints(ctx context.Context, tx *sql.Tx, role string, revision int64) (map[string]int64, error) {
	rows, err := tx.QueryContext(ctx, "SELECT permission,capability_version FROM role_permissions WHERE role_id=? AND revision=?", role, revision)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	versions := map[string]int64{}
	for rows.Next() {
		var id string
		var version int64
		if err := rows.Scan(&id, &version); err != nil {
			return nil, err
		}
		versions[id] = version
	}
	return versions, rows.Err()
}

func (s *Service) compatible(ctx context.Context, tx *sql.Tx, r api.Role) error {
	versions, err := storedPoints(ctx, tx, r.ID, r.Revision)
	if err != nil {
		return err
	}
	for id := range versions {
		if !s.catalog.currentPoint(versions, id) {
			return ErrConflict
		}
	}
	return nil
}

func (s *Service) create(ctx context.Context, in api.RoleCreate, source *api.RoleCopy, plan *changePlan) (api.Role, error) {
	action := "role.create"
	if source != nil {
		action = "role.copy"
	}
	var r api.Role
	err := s.mutate(ctx, plan, action, "iam.roles", func(ctx context.Context, tx *sql.Tx, a identity) error {
		if !customName(in.Name) {
			return ErrInvalid
		}
		if source != nil {
			original, err := readRole(ctx, tx, a.space.ID, source.ID)
			if err != nil {
				return err
			}
			if original.Builtin == rootBuiltin {
				return ErrDenied
			}
			if original.Revision != source.Revision || original.State == "archived" {
				return ErrConflict
			}
			if err := s.compatible(ctx, tx, original); err != nil {
				return err
			}
			in.Permissions = original.Permissions
		}
		if err := s.validatePoints(ctx, tx, a, in.Permissions); err != nil {
			return err
		}
		r = api.Role{ID: rand.Text(), Name: in.Name, State: "active", Revision: 1, Permissions: slices.Clone(in.Permissions)}
		slices.Sort(r.Permissions)
		res, err := tx.ExecContext(ctx, `INSERT INTO roles(id,space_id,name,state,revision)
    VALUES(?,?,?,'active',1) ON CONFLICT(space_id,name) DO NOTHING`, r.ID, a.space.ID, r.Name)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return ErrConflict
		}
		if err := s.persistVersion(ctx, tx, a, r); err != nil {
			return err
		}
		if err := bump(ctx, tx, a.space.ID); err != nil {
			return err
		}
		return s.bus.Audit(ctx, tx, a.trace(r.ID), action, "ok")
	})
	if err != nil {
		return api.Role{}, err
	}
	return r, nil
}

func (s *Service) CreateRole(ctx context.Context, in api.RoleCreate) (api.Role, error) {
	return s.create(ctx, in, nil, nil)
}
func (s *Service) CopyRole(ctx context.Context, in api.RoleCopy) (api.Role, error) {
	return s.create(ctx, api.RoleCreate{Name: in.Name}, &in, nil)
}

func (s *Service) UpdateRole(ctx context.Context, in api.RoleUpdate) (api.Role, error) {
	return s.updateRole(ctx, in, nil)
}

func (s *Service) updateRole(ctx context.Context, in api.RoleUpdate, plan *changePlan) (api.Role, error) {
	var r api.Role
	err := s.mutate(ctx, plan, "role.update", "iam.roles", func(ctx context.Context, tx *sql.Tx, a identity) error {
		old, err := readRole(ctx, tx, a.space.ID, in.ID)
		if err != nil {
			return err
		}
		if old.Builtin != "" {
			return ErrDenied
		}
		if old.Revision != in.Revision || old.State == "archived" {
			return ErrConflict
		}
		if !customName(in.Name) || !slices.Contains([]string{"active", "disabled", "archived"}, in.State) {
			return ErrInvalid
		}
		r = api.Role{ID: old.ID, Revision: old.Revision + 1, Name: in.Name, State: in.State, Permissions: slices.Clone(in.Permissions)}
		slices.Sort(r.Permissions)
		if err := s.checkRevision(ctx, tx, a, old, r); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `UPDATE OR IGNORE roles SET name=?,revision=?,state=? WHERE space_id=? AND id=? AND revision=? AND builtin IS NULL`,
			r.Name, r.Revision, r.State, a.space.ID, r.ID, old.Revision)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return ErrConflict
		}
		if err := s.persistVersion(ctx, tx, a, r); err != nil {
			return err
		}
		if err := bump(ctx, tx, a.space.ID); err != nil {
			return err
		}
		return s.bus.Audit(ctx, tx, a.trace(r.ID), "role.update", "ok")
	})
	if err != nil {
		return api.Role{}, err
	}
	return r, nil
}

func (s *Service) checkRevision(ctx context.Context, tx *sql.Tx, a identity, old, next api.Role) error {
	if err := s.compatible(ctx, tx, old); err != nil {
		return err
	}
	if err := s.validatePoints(ctx, tx, a, next.Permissions); err != nil && !(next.State != "active" && slices.Equal(old.Permissions, next.Permissions) && errors.Is(err, ErrDenied)) {
		return err
	}
	for _, id := range old.Permissions {
		if err := s.within(ctx, tx, a, id, nil, 0, 0); err != nil {
			return err
		}
	}
	bindings, err := readBindings(ctx, tx, a.space.ID, old.ID)
	if err != nil {
		return err
	}
	now := s.bus.Now().UnixMilli()
	for _, b := range bindings {
		if b.Revoked || b.EndsAt != 0 && b.EndsAt <= now {
			continue
		}
		if err := s.authorize(ctx, tx, a, "iam.bindings"); err != nil {
			return err
		}
		target, err := targetMember(ctx, tx, a, b.MemberID)
		if err != nil {
			return err
		}
		// Include disabled members, future assignments, and alternate identities.
		if target.self(a) {
			return ErrDenied
		}
		if b.GroupID != "" && expands(old, next) {
			if err := s.checkGroupRevision(ctx, tx, a, b, next); err != nil {
				return err
			}
		}
		for _, r := range []api.Role{old, next} {
			if err := s.coversGrant(ctx, tx, a, r, b.Grant); err != nil {
				return err
			}
		}
	}
	return nil
}

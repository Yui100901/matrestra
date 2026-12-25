package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
)

func (s *Service) coversGrant(ctx context.Context, tx *sql.Tx, a identity, r api.Role, in api.Grant) error {
	if len(in.Scopes) == 0 || len(in.Scopes) > 100 {
		return ErrInvalid
	}
	seen := map[api.Scope]bool{}
	for _, sc := range in.Scopes {
		if !domain.Valid(sc, true) || seen[sc] {
			return ErrInvalid
		}
		seen[sc] = true
		for _, id := range r.Permissions {
			if s.catalog.byID[id].Scope == "space" && sc != domain.Whole {
				return ErrInvalid
			}
			if err := s.within(ctx, tx, a, id, &sc, in.StartsAt, in.EndsAt); err != nil {
				return err
			}
		}
	}
	if isAdmin(r.Builtin) {
		// An administrator receives separate limits. Prove authority for every
		// such point too, including any newly installed module.
		for _, id := range s.catalog.ids {
			if isPlatform(id) != (r.Builtin == "platform_admin") {
				continue
			}
			if err := s.within(ctx, tx, a, id, &domain.Whole, in.StartsAt, in.EndsAt); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Service) Grant(ctx context.Context, in api.Grant) (api.Binding, error) {
	return s.assign(ctx, in, nil)
}

func (s *Service) assign(ctx context.Context, in api.Grant, plan *changePlan) (api.Binding, error) {
	var out api.Binding
	err := s.mutate(ctx, plan, "binding.create", "iam.bindings", func(ctx context.Context, tx *sql.Tx, a identity) error {
		var err error
		out, err = s.grant(ctx, tx, a, in, "")
		if err != nil {
			return err
		}
		return bump(ctx, tx, a.space.ID)
	})
	if err != nil {
		return api.Binding{}, err
	}
	return out, nil
}

func (s *Service) grant(ctx context.Context, tx *sql.Tx, a identity, in api.Grant, group string) (api.Binding, error) {
	var zero api.Binding
	target, err := targetMember(ctx, tx, a, in.MemberID)
	if err != nil {
		return zero, err
	}
	if !target.enabled || target.self(a) {
		return zero, ErrDenied
	}
	r, err := readRole(ctx, tx, a.space.ID, in.RoleID)
	if err != nil {
		return zero, err
	}
	if r.Builtin == rootBuiltin {
		return zero, ErrDenied
	}
	if r.Revision != in.RoleRevision || r.State != "active" {
		return zero, ErrConflict
	}
	if len(r.Permissions) == 0 {
		return zero, ErrInvalid
	}
	if isAdmin(r.Builtin) && (target.kind != "person" || target.mustChange) {
		return zero, ErrDenied
	}
	if err := s.compatible(ctx, tx, r); err != nil {
		return zero, err
	}
	if err := s.validatePoints(ctx, tx, a, r.Permissions); err != nil {
		return zero, err
	}
	in.StartsAt, err = interval(s.bus.Now().UnixMilli(), in.StartsAt, in.EndsAt)
	if err != nil {
		return zero, err
	}
	if err := s.coversGrant(ctx, tx, a, r, in); err != nil {
		return zero, err
	}
	out := api.Binding{ID: rand.Text(), Revision: 1, Grant: in, GroupID: group}
	_, err = tx.ExecContext(ctx, `INSERT INTO role_bindings(id,space_id,member_id,role_id,starts_at,ends_at,granted_by,group_id)
  VALUES(?,?,?,?,?,?,?,nullif(?,''))`, out.ID, a.space.ID, in.MemberID, in.RoleID, in.StartsAt, in.EndsAt, a.principal, group)
	if err != nil {
		return zero, err
	}
	for _, sc := range in.Scopes {
		if _, err := tx.ExecContext(ctx, "INSERT INTO binding_scopes VALUES(?,?,?,?,?)", out.ID, sc.Project, sc.Environment, sc.Node, sc.Object); err != nil {
			return zero, err
		}
	}
	if err := s.adminLimits(ctx, tx, a, out, r.Builtin); err != nil {
		return zero, err
	}
	return out, s.bus.Audit(ctx, tx, a.trace(out.ID), "binding.create", "ok")
}

func (s *Service) Withdraw(ctx context.Context, in api.Withdrawal) error {
	return s.withdraw(ctx, in, nil)
}

func (s *Service) withdraw(ctx context.Context, in api.Withdrawal, plan *changePlan) error {
	return s.mutate(ctx, plan, "binding.revoke", "iam.bindings", func(ctx context.Context, tx *sql.Tx, a identity) error {
		var role, issuer string
		err := tx.QueryRowContext(ctx, "SELECT role_id,granted_by FROM role_bindings WHERE space_id=? AND id=?", a.space.ID, in.ID).Scan(&role, &issuer)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrDenied
		}
		if err != nil {
			return err
		}
		r, err := readRole(ctx, tx, a.space.ID, role)
		if err != nil {
			return err
		}
		if r.Builtin == rootBuiltin {
			return ErrDenied
		}
		bindings, err := readBindings(ctx, tx, a.space.ID, role)
		if err != nil {
			return err
		}
		for _, b := range bindings {
			if b.ID != in.ID {
				continue
			}
			if b.Revoked || b.Revision != in.Revision {
				return ErrConflict
			}
			if issuer != a.principal {
				if err := s.coversGrant(ctx, tx, a, r, b.Grant); err != nil {
					return err
				}
			}
			if err := s.retire(ctx, tx, a, b.ID); err != nil {
				return err
			}
			// A targeted withdrawal invalidates stale group edits too.
			if b.GroupID != "" {
				if _, err := tx.ExecContext(ctx, "UPDATE iam_grant_groups SET revision=revision+1 WHERE id=? AND space_id=?", b.GroupID, a.space.ID); err != nil {
					return err
				}
			}
			if isAdmin(r.Builtin) {
				if err := s.administrators(ctx, tx, a.space.ID); err != nil {
					return err
				}
			}
			return bump(ctx, tx, a.space.ID)
		}
		return ErrDenied
	})
}

func (s *Service) retire(ctx context.Context, tx *sql.Tx, a identity, id string) error {
	now := s.bus.Now().UnixMilli()
	res, err := tx.ExecContext(ctx, "UPDATE role_bindings SET revision=revision+1,revoked_at=? WHERE id=? AND space_id=? AND revoked_at IS NULL", now, id, a.space.ID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return ErrConflict
	}
	if _, err := tx.ExecContext(ctx, "UPDATE delegation_limits SET revision=revision+1,revoked_at=? WHERE admin_binding=? AND space_id=? AND revoked_at IS NULL", now, id, a.space.ID); err != nil {
		return err
	}
	return s.bus.Audit(ctx, tx, a.trace(id), "binding.revoke", "ok")
}

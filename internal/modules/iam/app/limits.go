package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	"github.com/Yui100901/matrestra/internal/platform/store"
)

func isPlatform(permission string) bool {
	return permission == "platform.modules" || permission == "platform.spaces"
}
func isAdmin(code string) bool { return code == "platform_admin" || code == "space_admin" }

// Administrative delegation is a snapshot, tied to the qualifying binding.
// Copying the role or assigning an equivalent custom role never creates it.
func (s *Service) adminLimits(ctx context.Context, tx *sql.Tx, a identity, b api.Binding, code string) error {
	if !isAdmin(code) && code != rootBuiltin {
		return nil
	}
	for _, id := range s.catalog.ids {
		if code != rootBuiltin && isPlatform(id) != (code == "platform_admin") {
			continue
		}
		l := api.Limit{ID: rand.Text(), Revision: 1, Automatic: true, Delegate: api.Delegate{
			MemberID: b.MemberID, Permission: id, Scope: domain.Whole, StartsAt: b.StartsAt, EndsAt: b.EndsAt,
		}}
		if err := s.saveLimit(ctx, tx, a, l, b.ID); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) saveLimit(ctx context.Context, tx *sql.Tx, a identity, l api.Limit, admin string) error {
	sc := l.Scope
	_, err := tx.ExecContext(ctx, `INSERT INTO delegation_limits
  (id,space_id,member_id,permission,capability_version,project,environment,node,object_id,starts_at,ends_at,issuer,admin_binding)
  VALUES(?,?,?,?,?,?,?,?,?,?,?,?,nullif(?,''))`, l.ID, a.space.ID, l.MemberID, l.Permission, s.catalog.byID[l.Permission].Version,
		sc.Project, sc.Environment, sc.Node, sc.Object, l.StartsAt, l.EndsAt, a.principal, admin)
	if err != nil {
		return err
	}
	return s.bus.Audit(ctx, tx, a.trace(l.ID), "limit.create", "ok")
}

// A single active limit must cover the whole scope and interval. Having
// permission to execute an operation is deliberately absent from this check.
func (s *Service) within(ctx context.Context, tx *sql.Tx, a identity, id string, target *api.Scope, from, until int64) error {
	now := s.bus.Now().UnixMilli()
	rows, err := tx.QueryContext(ctx, `SELECT l.project,l.environment,l.node,l.object_id,l.starts_at,l.ends_at
 FROM delegation_limits l LEFT JOIN role_bindings b ON b.id=l.admin_binding
 WHERE l.space_id=? AND l.member_id=? AND l.permission=? AND l.capability_version=? AND l.revoked_at IS NULL
 AND (l.admin_binding IS NULL OR (b.member_id=l.member_id AND b.revoked_at IS NULL))
 AND l.starts_at<=? AND (l.ends_at=0 OR l.ends_at>?)`, a.space.ID, a.member.ID, id, s.catalog.byID[id].Version, now, now)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var limit api.Scope
		var start, end int64
		if err := rows.Scan(&limit.Project, &limit.Environment, &limit.Node, &limit.Object, &start, &end); err != nil {
			return err
		}
		if target == nil || domain.Covers(limit, *target) && domain.Contains(start, end, max(now, from), until) {
			return nil
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return ErrDenied
}

type memberTarget struct {
	principal, person, kind string
	enabled, mustChange     bool
	revision, epoch         int64
}

func targetMember(ctx context.Context, tx *sql.Tx, a identity, id string) (memberTarget, error) {
	var m memberTarget
	err := store.Repeated(tx).QueryRowContext(ctx, `SELECT p.id,coalesce(p.person_id,''),p.kind,m.enabled AND p.enabled,p.must_change,m.revision,p.epoch
  FROM memberships m JOIN principals p ON m.principal_id=p.id WHERE m.space_id=? AND m.id=?`, a.space.ID, id).Scan(
		&m.principal, &m.person, &m.kind, &m.enabled, &m.mustChange, &m.revision, &m.epoch)
	if errors.Is(err, sql.ErrNoRows) {
		return m, ErrDenied
	}
	return m, err
}

func (m memberTarget) self(a identity) bool {
	return a.principal == m.principal || a.person != "" && a.person == m.person
}

func interval(now int64, start, end int64) (int64, error) {
	if start == 0 {
		start = now
	}
	if start < 0 || end < 0 || end != 0 && end <= max(now, start) {
		return 0, ErrInvalid
	}
	return start, nil
}

func (s *Service) Delegate(ctx context.Context, in api.Delegate) (api.Limit, error) {
	var out api.Limit
	err := s.run(ctx, "limit.create", "iam.delegation", func(ctx context.Context, tx *sql.Tx, a identity) error {
		if err := s.within(ctx, tx, a, "iam.delegation", &domain.Whole, s.bus.Now().UnixMilli(), in.EndsAt); err != nil {
			return err
		}
		m, err := targetMember(ctx, tx, a, in.MemberID)
		if err != nil {
			return err
		}
		if m.self(a) || !m.enabled || m.kind != "person" || isPlatform(in.Permission) || strings.HasPrefix(in.Permission, "iam.") {
			return ErrDenied
		}
		if ok, err := s.enabled(ctx, tx, in.Permission); err != nil {
			return err
		} else if !ok {
			return ErrDenied
		}
		if !domain.Valid(in.Scope, true) || s.catalog.byID[in.Permission].Scope == "space" && in.Scope != domain.Whole {
			return ErrInvalid
		}
		in.StartsAt, err = interval(s.bus.Now().UnixMilli(), in.StartsAt, in.EndsAt)
		if err != nil {
			return err
		}
		if err := s.within(ctx, tx, a, in.Permission, &in.Scope, in.StartsAt, in.EndsAt); err != nil {
			return err
		}
		out = api.Limit{ID: rand.Text(), Revision: 1, Version: s.catalog.byID[in.Permission].Version, Delegate: in}
		if err := s.saveLimit(ctx, tx, a, out, ""); err != nil {
			return err
		}
		return bump(ctx, tx, a.space.ID)
	})
	if err != nil {
		return api.Limit{}, err
	}
	return out, nil
}

func (s *Service) WithdrawLimit(ctx context.Context, in api.Withdrawal) error {
	return s.run(ctx, "limit.revoke", "iam.delegation", func(ctx context.Context, tx *sql.Tx, a identity) error {
		var permission, issuer string
		err := tx.QueryRowContext(ctx, "SELECT permission,issuer FROM delegation_limits WHERE space_id=? AND id=? AND admin_binding IS NULL", a.space.ID, in.ID).Scan(&permission, &issuer)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrDenied
		}
		if err != nil {
			return err
		}
		if issuer != a.principal {
			if err := s.within(ctx, tx, a, permission, &domain.Whole, s.bus.Now().UnixMilli(), 0); err != nil {
				return err
			}
		}
		r, err := tx.ExecContext(ctx, `UPDATE delegation_limits SET revoked_at=?,revision=revision+1
    WHERE id=? AND space_id=? AND revision=? AND revoked_at IS NULL`, s.bus.Now().UnixMilli(), in.ID, a.space.ID, in.Revision)
		if err != nil {
			return err
		}
		if n, err := r.RowsAffected(); err != nil || n != 1 {
			return ErrConflict
		}
		if err := bump(ctx, tx, a.space.ID); err != nil {
			return err
		}
		return s.bus.Audit(ctx, tx, a.trace(in.ID), "limit.revoke", "ok")
	})
}

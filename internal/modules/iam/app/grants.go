package app

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/Yui100901/matrestra/internal/platform/lifecycle"
)

// Only unrestricted bindings can authorize actions on a whole space.
func (s *Service) permissions(ctx context.Context, tx *sql.Tx, a identity) ([]string, error) {
	return s.whole(ctx, tx, a, "")
}

func (s *Service) whole(ctx context.Context, tx *sql.Tx, a identity, admitted string) ([]string, error) {
	now := s.bus.Now().UnixMilli()
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT p.permission,p.capability_version
 FROM role_bindings b JOIN roles r ON r.id=b.role_id AND r.space_id=b.space_id
 JOIN role_permissions p ON p.role_id=r.id AND p.revision=r.revision
 JOIN binding_scopes scope ON scope.binding_id=b.id
 WHERE b.member_id=? AND b.space_id=? AND r.state='active' AND b.revoked_at IS NULL
 AND b.starts_at<=? AND (b.ends_at=0 OR b.ends_at>?)
 AND scope.project='*' AND scope.environment='*' AND scope.node='*' AND scope.object_id='*'
 ORDER BY p.permission`, a.member.ID, a.space.ID, now, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var value string
		var version int64
		if err := rows.Scan(&value, &version); err != nil {
			return nil, err
		}
		p, ok := s.catalog.byID[value]
		if !ok || p.Scope != "space" || p.Version != version || p.Policy != "ordinary" {
			continue
		}
		if owner(value) != admitted {
			if enabled, err := s.enabled(ctx, tx, value); err != nil {
				return nil, err
			} else if !enabled {
				continue
			}
		}
		out = append(out, value)
	}
	return out, rows.Err()
}

func (s *Service) authorize(ctx context.Context, tx *sql.Tx, a identity, permission string) error {
	if a.mustChange {
		return ErrDenied
	}
	values, err := s.permissions(ctx, tx, a)
	if err != nil {
		return err
	}
	for _, v := range values {
		if v == permission {
			return nil
		}
	}
	return ErrDenied
}

// Authorize is the lifecycle adapter. The caller owns the same transaction
// used to check both module admission and the current permission revision.
func (s *Service) Authorize(ctx context.Context, tx *sql.Tx, permission, module string) (lifecycle.Identity, error) {
	a, err := s.current(ctx, tx)
	if err != nil {
		return lifecycle.Identity{}, err
	}
	// The lifecycle manager already gated this specific module and entry,
	// including receipt-only admission during drain.
	points, err := s.whole(ctx, tx, a, module)
	if err != nil {
		return lifecycle.Identity{}, err
	}
	if a.mustChange || !slices.Contains(points, permission) {
		return lifecycle.Identity{}, ErrDenied
	}
	return lifecycle.Identity{Space: a.space.ID, Actor: a.principal, Subject: a.member.ID, Revision: a.version()}, nil
}

// Validate the POST-mutation state under the single writer. Expiring or
// partial grants and non-human identities cannot keep an admin seat alive.
func (s *Service) administrators(ctx context.Context, tx *sql.Tx, space string) error {
	for _, kind := range []string{"space_admin", "platform_admin"} {
		var one int
		err := tx.QueryRowContext(ctx, `SELECT 1 FROM role_bindings b JOIN roles r ON r.id=b.role_id
   JOIN memberships m ON m.id=b.member_id JOIN principals p ON p.id=m.principal_id
   JOIN binding_scopes sc ON sc.binding_id=b.id
   WHERE r.builtin=? AND (r.space_id=? OR r.builtin='platform_admin')
   AND b.revoked_at IS NULL AND b.starts_at<=? AND b.ends_at=0 AND r.state='active'
   AND sc.project='*' AND sc.environment='*' AND sc.node='*' AND sc.object_id='*'
   AND p.kind='person' AND p.enabled=1 AND p.must_change=0 AND m.enabled=1 LIMIT 1`, kind, space, s.bus.Now().UnixMilli()).Scan(&one)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrLastAdmin
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func bump(ctx context.Context, tx *sql.Tx, space string) error {
	_, err := tx.ExecContext(ctx, "UPDATE spaces SET revision=revision+1 WHERE id=?", space)
	return err
}

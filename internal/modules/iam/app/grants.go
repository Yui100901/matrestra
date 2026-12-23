package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"

	"github.com/Yui100901/matrestra/internal/platform/lifecycle"
)

type template struct {
	code, name  string
	permissions []string
}

func (s *Service) seed(ctx context.Context, tx *sql.Tx, a identity) error {
	list := []template{
		{"platform_admin", "平台管理员", []string{"platform.modules", "platform.spaces"}},
		{"space_admin", "空间管理员", []string{"iam.members", "iam.roles", "iam.bindings", "iam.delegation"}},
		{"audit_viewer", "审计查看员", []string{"platform.audit"}},
	}
	for _, t := range list {
		id := rand.Text()
		if _, err := tx.ExecContext(ctx, "INSERT INTO roles(id,space_id,builtin,name,state,revision) VALUES(?,?,?,?,'active',1)", id, a.space.ID, t.code, t.name); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO role_versions VALUES(?,1,?,'active',?,?)", id, t.name, a.principal, s.bus.Now().UnixMilli()); err != nil {
			return err
		}
		for _, permission := range t.permissions {
			if _, err := tx.ExecContext(ctx, "INSERT INTO role_permissions(role_id,revision,permission) VALUES(?,1,?)", id, permission); err != nil {
				return err
			}
		}
	}
	return nil
}

// Only unrestricted bindings can authorize actions on a whole space.
func (s *Service) permissions(ctx context.Context, tx *sql.Tx, a identity) ([]string, error) {
	now := s.bus.Now().UnixMilli()
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT p.permission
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
		if err := rows.Scan(&value); err != nil {
			return nil, err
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
	if err := s.authorize(ctx, tx, a, permission); err != nil {
		return lifecycle.Identity{}, err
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

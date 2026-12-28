package app

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	"github.com/Yui100901/matrestra/internal/platform/lifecycle"
)

// A dependency must exist at its current capability version in the very
// same role revision. Another role cannot make a stale point usable.
func (c catalog) currentPoint(versions map[string]int64, id string) bool {
	p, ok := c.byID[id]
	if !ok || versions[id] != p.Version {
		return false
	}
	for _, dep := range p.Requires {
		if !c.currentPoint(versions, dep) {
			return false
		}
	}
	return true
}

// Only unrestricted bindings can authorize actions on a whole space.
func (s *Service) permissions(ctx context.Context, tx *sql.Tx, a identity) ([]string, error) {
	points, _, err := s.whole(ctx, tx, a, "")
	return points, err
}

// Calculate one horizon from the same active sources and current revisions
// used for authorization. A zero end denotes a permanent source. Future,
// disabled and superseded grants must never shorten a visible result.
func (s *Service) whole(ctx context.Context, tx *sql.Tx, a identity, admitted string) ([]string, int64, error) {
	now := s.bus.Now().UnixMilli()
	rows, err := tx.QueryContext(ctx, `SELECT r.id,p.permission,p.capability_version,b.ends_at
 FROM (
 SELECT b.space_id,b.role_id,CASE WHEN MIN(b.ends_at)=0 THEN 0 ELSE MAX(b.ends_at) END AS ends_at
 FROM role_bindings b JOIN binding_scopes scope ON scope.binding_id=b.id
 WHERE b.member_id=? AND b.space_id=? AND b.revoked_at IS NULL
 AND b.starts_at<=? AND (b.ends_at=0 OR b.ends_at>?)
 AND scope.project='*' AND scope.environment='*' AND scope.node='*' AND scope.object_id='*'
 GROUP BY b.space_id,b.role_id
 ) b JOIN roles r ON r.id=b.role_id AND r.space_id=b.space_id
 JOIN role_permissions p ON p.role_id=r.id AND p.revision=r.revision
 WHERE r.state='active'`, a.member.ID, a.space.ID, now, now)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	type activeRole struct {
		versions map[string]int64
		end      int64
	}
	byRole := map[string]activeRole{}
	for rows.Next() {
		var role, value string
		var version, end int64
		if err := rows.Scan(&role, &value, &version, &end); err != nil {
			return nil, 0, err
		}
		if byRole[role].versions == nil {
			byRole[role] = activeRole{versions: map[string]int64{}, end: end}
		}
		byRole[role].versions[value] = version
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	eligible := map[string]int64{}
	for _, role := range byRole {
		for value := range role.versions {
			p := s.catalog.byID[value]
			if p.Scope != "space" || p.Policy != "ordinary" || !s.catalog.currentPoint(role.versions, value) {
				continue
			}
			if until, ok := eligible[value]; !ok || until != 0 && (role.end == 0 || role.end > until) {
				eligible[value] = role.end
			}
		}
	}
	out := []string{}
	var validUntil int64
	for _, value := range s.catalog.ids {
		until, ok := eligible[value]
		if !ok {
			continue
		}
		if owner(value) != admitted {
			if enabled, err := s.enabled(ctx, tx, value); err != nil {
				return nil, 0, err
			} else if !enabled {
				continue
			}
		}
		out = append(out, value)
		if until != 0 && (validUntil == 0 || until < validUntil) {
			validUntil = until
		}
	}
	return out, validUntil, nil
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
	points, _, err := s.whole(ctx, tx, a, module)
	if err != nil {
		return lifecycle.Identity{}, err
	}
	if a.mustChange || !slices.Contains(points, permission) {
		return lifecycle.Identity{}, ErrDenied
	}
	return lifecycle.Identity{Space: a.space.ID, Actor: a.principal, Subject: a.member.ID, Revision: a.version()}, nil
}

// CanSummarize checks unrestricted object rights for a lifecycle aggregate.
// A module operator with partial or no business access gets a redacted warning.
func (s *Service) CanSummarize(ctx context.Context, tx *sql.Tx, points []string) (bool, error) {
	a, err := s.current(ctx, tx)
	if err != nil {
		return false, err
	}
	for _, point := range points {
		grants, err := s.grantsForObject(ctx, tx, a, point)
		if errors.Is(err, ErrDenied) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		whole := false
		for _, g := range grants {
			if g.Scope == domain.Whole && domain.Active(s.bus.Now().UnixMilli(), g.StartsAt, g.EndsAt) {
				whole = true
				break
			}
		}
		if !whole {
			return false, nil
		}
	}
	return len(points) > 0, nil
}

// Validate the POST-mutation state under the single writer. Expiring or
// partial grants and non-human identities cannot keep an admin seat alive.
func (s *Service) administrators(ctx context.Context, tx *sql.Tx, space string) error {
	for _, kind := range []string{"space_admin", "platform_admin"} {
		var one int
		err := tx.QueryRowContext(ctx, `SELECT 1 FROM role_bindings b JOIN roles r ON r.id=b.role_id
   JOIN memberships m ON m.id=b.member_id JOIN principals p ON p.id=m.principal_id
   JOIN binding_scopes sc ON sc.binding_id=b.id
   WHERE (r.builtin=? OR (r.builtin=? AND p.id=(SELECT root_principal FROM iam_setup WHERE singleton=1)))
   AND (r.space_id=? OR r.builtin='platform_admin')
   AND b.revoked_at IS NULL AND b.starts_at<=? AND b.ends_at=0 AND r.state='active'
   AND sc.project='*' AND sc.environment='*' AND sc.node='*' AND sc.object_id='*'
   AND p.kind='person' AND p.enabled=1 AND p.must_change=0 AND m.enabled=1 LIMIT 1`, kind, rootBuiltin, space, s.bus.Now().UnixMilli()).Scan(&one)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrLastAdmin
		}
		if err != nil {
			return err
		}
	}
	// Revoking a source-space seat must never strand a previously stopped
	// space without an administrator able to restore it.
	return s.ensureRecovery(ctx, tx, "")
}

func bump(ctx context.Context, tx *sql.Tx, space string) error {
	_, err := tx.ExecContext(ctx, "UPDATE spaces SET revision=revision+1 WHERE id=?", space)
	return err
}

package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
)

// AdoptPermission is a stopped-instance installation operation only. No HTTP
// adapter exposes it. An upgrade must not silently enlarge an old delegation
// snapshot. Append one reviewed, installed point to a named permanent space
// administrator binding, without changing any role or execution grant.
func (s *Service) AdoptPermission(ctx context.Context, space, member, point string, version int64) error {
	p, ok := s.catalog.byID[point]
	if !ok || p.Version != version || owner(point) == "iam" || owner(point) == "platform" || !handle.MatchString(space) || !handle.MatchString(member) {
		return ErrInvalid
	}
	return s.bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		now := s.bus.Now().UnixMilli()
		var a identity
		a.principal = "installer"
		var binding string
		err := tx.QueryRowContext(ctx, `SELECT z.id,m.id,b.id FROM spaces z JOIN memberships m ON m.space_id=z.id
 JOIN principals p ON p.id=m.principal_id JOIN role_bindings b ON b.space_id=z.id AND b.member_id=m.id
 JOIN binding_scopes sc ON sc.binding_id=b.id JOIN roles r ON r.id=b.role_id AND r.space_id=z.id
 WHERE z.slug=? AND m.handle=? AND m.enabled=1 AND p.enabled=1 AND p.kind='person' AND p.must_change=0
 AND r.builtin='space_admin' AND r.state='active' AND b.starts_at<=? AND b.ends_at=0 AND b.revoked_at IS NULL
 AND sc.project='*' AND sc.environment='*' AND sc.node='*' AND sc.object_id='*'
 ORDER BY b.starts_at,b.id LIMIT 1`, space, member, now).Scan(&a.space.ID, &a.member.ID, &binding)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrDenied
		}
		if err != nil {
			return err
		}
		var n int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM delegation_limits WHERE admin_binding=? AND permission=?", binding, point).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			return ErrConflict
		}
		l := api.Limit{ID: rand.Text(), Revision: 1, Automatic: true, Delegate: api.Delegate{MemberID: a.member.ID, Permission: point, Scope: domain.Whole, StartsAt: now}}
		if err := s.saveLimit(ctx, tx, a, l, binding); err != nil {
			return err
		}
		if err := bump(ctx, tx, a.space.ID); err != nil {
			return err
		}
		return s.bus.Audit(ctx, tx, a.trace(point), "limit.adopt", "ok")
	})
}

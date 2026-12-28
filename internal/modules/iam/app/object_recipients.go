package app

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// CoversObjectScope checks whether one live grant spans a complete
// collection. Demand continues to accept concrete object IDs only.
func (s *Service) CoversObjectScope(ctx context.Context, tx *sql.Tx, point string, scope api.Scope) bool {
	viewer, err := s.current(ctx, tx)
	if err != nil || viewer.mustChange || s.catalog.byID[point].Policy != "ordinary" {
		return false
	}
	grants, err := s.grantsForObject(ctx, tx, viewer, point)
	if err != nil {
		return false
	}
	for _, grant := range grants {
		if domain.Covers(grant.Scope, scope) && domain.Active(s.bus.Now().UnixMilli(), grant.StartsAt, grant.EndsAt) {
			return true
		}
	}
	return false
}

// ObjectRecipients is an internal picker, never a public directory. A
// caller must hold the directory right and the same concrete object rights
// as the people it may offer. Re-run in the transfer transaction.
func (s *Service) ObjectRecipients(ctx context.Context, tx *sql.Tx, checks ...access.ObjectCheck) ([]api.Recipient, error) {
	viewer, err := s.current(ctx, tx)
	if err != nil {
		return nil, err
	}
	if len(checks) == 0 || viewer.mustChange {
		return nil, ErrDenied
	}
	if err = s.authorize(ctx, tx, viewer, "iam.members"); err != nil {
		return nil, err
	}
	if _, err = s.ObjectStamp(ctx, tx, viewer.space.ID, viewer.member.ID, "person", checks...); err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT m.id,m.display_name,m.revision
 FROM memberships m JOIN principals p ON p.id=m.principal_id
 WHERE m.space_id=? AND m.enabled=1 AND p.enabled=1 AND p.must_change=0 AND p.kind='person'
 ORDER BY m.display_name,m.id`, viewer.space.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []api.Recipient{}
	for rows.Next() {
		var r api.Recipient
		if err := rows.Scan(&r.ID, &r.DisplayName, &r.Revision); err != nil {
			return nil, err
		}
		if _, err := s.ObjectStamp(ctx, tx, viewer.space.ID, r.ID, "person", checks...); err == nil {
			out = append(out, r)
		} else if !errors.Is(err, ErrDenied) {
			return nil, err
		}
	}
	return out, rows.Err()
}

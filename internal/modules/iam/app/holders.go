package app

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Yui100901/matrestra/api"
)

// Holders is an internal projection for permission-specific recipient
// pickers. The caller must separately authorize management of the resource.
func (s *Service) Holders(ctx context.Context, tx *sql.Tx, point string) ([]api.Recipient, error) {
	viewer, err := s.current(ctx, tx)
	if err != nil {
		return nil, err
	}
	if viewer.mustChange || s.catalog.byID[point].Scope != "space" {
		return nil, ErrDenied
	}
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT m.id,m.display_name,m.revision
 FROM memberships m JOIN principals p ON p.id=m.principal_id
 JOIN role_bindings b ON b.member_id=m.id AND b.space_id=m.space_id
 JOIN roles r ON r.id=b.role_id AND r.space_id=m.space_id
 JOIN role_permissions rp ON rp.role_id=r.id AND rp.revision=r.revision
 WHERE m.space_id=? AND m.enabled=1 AND p.enabled=1 AND p.must_change=0
 AND b.revoked_at IS NULL AND rp.permission=? ORDER BY m.id`, viewer.space.ID, point)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []api.Recipient{}
	for rows.Next() {
		var r api.Recipient
		if err := rows.Scan(&r.ID, &r.DisplayName, &r.Revision); err != nil {
			return nil, err
		}
		a, err := liveMember(ctx, tx, viewer.space.ID, r.ID)
		if err != nil {
			return nil, err
		}
		if err = s.authorize(ctx, tx, a, point); err == nil {
			items = append(items, r)
		} else if !errors.Is(err, ErrDenied) {
			return nil, err
		}
	}
	return items, rows.Err()
}

package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	products "github.com/Yui100901/matrestra/internal/modules/products/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// History includes archived licenses. Resolve the exact product and license
// before querying events, since an event has no product scope of its own.
func (s *Service) History(ctx context.Context, q api.LicenseHistoryQuery) (api.LicenseHistoryPage, error) {
	var out api.LicenseHistoryPage
	err := s.Run(ctx, "licenses.history", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if err := s.Demand(ctx, tx, "licenses.read", products.Scope(q.ProductID)); err != nil {
			return err
		}
		if q.Limit < 1 || q.Limit > 100 || q.Before < 0 ||
			q.Action != "" && q.Action != "renew" && q.Action != "shorten" {
			return access.ErrInvalid
		}
		v, err := load(ctx, tx, a.Space, q.LicenseRef, s.Bus.Now().UnixMilli())
		if err != nil {
			return err
		}
		if _, err := s.Product(ctx, tx, a.Space, v.ProductID); err != nil {
			return err
		}
		out, err = history(ctx, tx, a.Space, q)
		return err
	})
	if err != nil {
		return api.LicenseHistoryPage{}, err
	}
	return out, nil
}

// Reuse the same projection and first-event guard for detail and older
// pages. Never reinterpret a corrupt migration event as a valid deadline.
func history(ctx context.Context, tx *sql.Tx, space string, q api.LicenseHistoryQuery) (api.LicenseHistoryPage, error) {
	out := api.LicenseHistoryPage{Events: []api.LicenseEvent{}}
	query := `SELECT action,subject,revision,at,expires_at,duration_seconds,duration_months FROM license_events e
 WHERE space_id=? AND license_id=? AND (revision<>1 OR NOT EXISTS(
 SELECT 1 FROM license_cutovers c WHERE c.space_id=e.space_id AND c.license_id=e.license_id) OR (
 e.action='licenses.issue' AND typeof(e.at)='integer' AND typeof(e.expires_at)='integer' AND typeof(e.duration_seconds)='integer' AND typeof(e.duration_months)='integer'))`
	args := []any{space, q.ID}
	if q.Before != 0 {
		query += " AND revision<?"
		args = append(args, q.Before)
	}
	if q.Action != "" {
		query += " AND action=?"
		args = append(args, "licenses."+q.Action)
	}
	rows, err := tx.QueryContext(ctx, query+" ORDER BY revision DESC LIMIT ?", append(args, q.Limit+1)...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		if len(out.Events) == q.Limit {
			out.Next = out.Events[len(out.Events)-1].Revision
			break
		}
		var e api.LicenseEvent
		if err := rows.Scan(&e.Action, &e.Subject, &e.Revision, &e.At, &e.ExpiresAt, &e.DurationSeconds, &e.DurationMonths); err != nil {
			return out, err
		}
		out.Events = append(out.Events, e)
	}
	return out, rows.Err()
}

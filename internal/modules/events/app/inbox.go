package app

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// subscribed only scans deliveries for this member. The historical delivery
// itself grants no access. Resolve current schemas and reapply the same field
// checks as the per-node feed before projecting even the pagination cursor.
func (s *Service) subscribed(ctx context.Context, tx *sql.Tx, a access.Subject, q api.FeedQuery, out *api.EventPage) error {
	if _, err := s.ScopeFilter(ctx, tx, "events.subscribe"); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT f.seq,f.body FROM event_deliveries d
 JOIN event_feed f ON f.space_id=d.space_id AND f.id=d.event_id
 WHERE d.space_id=? AND d.member_id=? AND (?=0 OR f.kind!='event') AND (?=0 OR f.seq<?)
 ORDER BY f.seq DESC`, a.Space, a.Member, q.AlertsOnly, q.Before, q.Before)
	if err != nil {
		return err
	}
	defer rows.Close()
	type fieldKey struct{ node, field string }
	visible := map[fieldKey]bool{}
	for rows.Next() {
		e, err := scanEvent(rows)
		if err != nil {
			return err
		}
		k := fieldKey{e.NodeID, e.Field}
		if _, ok := visible[k]; !ok {
			n, err := s.Resolve(ctx, tx, a.Space, k.node)
			if err == nil {
				err = s.readable(ctx, tx, n, k.field, true)
			}
			if err != nil && !errors.Is(err, access.ErrDenied) && !errors.Is(err, access.ErrInvalid) {
				return err
			}
			visible[k] = err == nil
		}
		if !visible[k] {
			continue
		}
		if len(out.Items) == 50 {
			out.Next = out.Items[49].Cursor
			break
		}
		// Measurements stay on the separately authorized node detail page.
		e.ValueJSON = ""
		out.Items = append(out.Items, e)
	}
	return rows.Err()
}

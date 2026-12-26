package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Unread counts this recipient's records, not a page of the inbox. The caller
// intersects the result with live nodes and the notices.read scope in this tx.
func Unread(ctx context.Context, tx *sql.Tx, a access.Subject) (map[string]api.DeviceUnread, error) {
	rows, err := tx.QueryContext(ctx, `SELECT node_id,count(*),sum(kind!='event')
 FROM member_notices WHERE space_id=? AND member_id=? AND read_at=0 GROUP BY node_id`, a.Space, a.Member)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]api.DeviceUnread{}
	for rows.Next() {
		var id string
		var counts api.DeviceUnread
		if err := rows.Scan(&id, &counts.Records, &counts.Alerts); err != nil {
			return nil, err
		}
		out[id] = counts
	}
	return out, rows.Err()
}

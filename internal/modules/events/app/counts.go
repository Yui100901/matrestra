package app

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// ActiveAlerts applies Board's revision and field rules to the caller's
// intersection of events.read and telemetry.read.
func ActiveAlerts(ctx context.Context, tx *sql.Tx, space string, visible map[string]api.NodeDetail) (map[string]int, error) {
	rows, err := tx.QueryContext(ctx, `SELECT node_id,field,payload FROM event_windows
 WHERE space_id=? AND enabled=1`, space)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var id, field string
		var raw []byte
		if err := rows.Scan(&id, &field, &raw); err != nil {
			return nil, err
		}
		n, ok := visible[id]
		if !ok || !hasField(n, "property."+field) {
			continue
		}
		var w watcher
		if err := json.Unmarshal(raw, &w); err != nil {
			return nil, err
		}
		status := w.Window.Status
		if status.Active && status.Policy.NodeRevision == n.Revision {
			out[id]++
		}
	}
	return out, rows.Err()
}

// Subscriptions validates the recorded actor, schema revision and live grant
// stamp as in Board. Reuse grant sources for this one transaction and member;
// checks still select the correct object and property/event read permission.
func (s *Service) Subscriptions(ctx context.Context, tx *sql.Tx, a access.Subject, visible map[string]api.NodeDetail) (map[string]int, error) {
	lookup, err := s.GrantLookup(ctx, tx, a)
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT node_id,field,payload FROM event_subscriptions
 WHERE space_id=? AND member_id=? AND enabled=1`, a.Space, a.Member)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var id, field string
		var raw []byte
		if err := rows.Scan(&id, &field, &raw); err != nil {
			return nil, err
		}
		n, ok := visible[id]
		if !ok || !hasField(n, field) {
			continue
		}
		var sub subscription
		if err := json.Unmarshal(raw, &sub); err != nil {
			return nil, err
		}
		f := sub.Follow
		if !f.Enabled || f.NodeID != id || f.NodeRevision != n.Revision || f.Field != field || sub.Owner.Actor != a {
			continue
		}
		stamp, err := lookup(tx, checks(n.Node, field, "events.subscribe")...)
		if errors.Is(err, access.ErrDenied) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if bytes.Equal(sub.Owner.Stamp, []byte(stamp)) {
			out[id]++
		}
	}
	return out, rows.Err()
}

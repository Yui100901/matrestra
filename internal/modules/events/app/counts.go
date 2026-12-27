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
	out := map[string]int{}
	err := s.scanSubscriptions(ctx, tx, a, visible, false, func(item api.SubscriptionItem) {
		if item.Follow.Enabled {
			out[item.Follow.NodeID]++
		}
	})
	return out, err
}

// Scan current configuration separately from deliveries. Only count effective
// grants. An authorized owner may also inspect and explicitly renew a stale
// binding. A manual unfollow replaces the payload with Enabled=false.
func (s *Service) scanSubscriptions(ctx context.Context, tx *sql.Tx, a access.Subject, visible map[string]api.NodeDetail, includePaused bool, visit func(api.SubscriptionItem)) error {
	lookup, err := s.GrantLookup(ctx, tx, a)
	if err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT node_id,field,revision,enabled,payload FROM event_subscriptions
 WHERE space_id=? AND member_id=? AND (enabled=1 OR ?) ORDER BY node_id,field`, a.Space, a.Member, includePaused)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, field string
		var revision int64
		var enabled bool
		var raw []byte
		if err := rows.Scan(&id, &field, &revision, &enabled, &raw); err != nil {
			return err
		}
		n, ok := visible[id]
		if !ok || !hasField(n, field) {
			continue
		}
		var sub subscription
		if err := json.Unmarshal(raw, &sub); err != nil {
			return err
		}
		f, owner := sub.Follow, sub.Owner.Actor
		if !f.Enabled || f.NodeID != id || f.Field != field || owner.Space != a.Space || owner.Member != a.Member || owner.Person != a.Person || owner.Principal != a.Principal {
			continue
		}
		stamp, err := lookup(tx, checks(n.Node, field, "events.subscribe")...)
		if errors.Is(err, access.ErrDenied) {
			continue
		}
		if err != nil {
			return err
		}
		// Only a module stop retains the enabled payload and advances its
		// revision once. A subsequent device change still needs field review.
		if !enabled && revision != f.Revision+1 {
			continue
		}
		item := api.SubscriptionItem{Name: n.Name, Follow: f, State: "active"}
		switch {
		case f.NodeRevision != n.Revision:
			item.State = "changed"
			item.PreviousNodeRevision = f.NodeRevision
		case !enabled:
			item.State = "paused"
		case revision != f.Revision || owner != a || !bytes.Equal(sub.Owner.Stamp, []byte(stamp)):
			item.State = "changed"
		}
		item.Follow.Revision = revision
		item.Follow.NodeRevision = n.Revision
		item.Follow.Enabled = item.State == "active"
		visit(item)
	}
	return rows.Err()
}

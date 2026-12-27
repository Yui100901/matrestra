package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/api"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Resolve the intersection once per request. A property grant never
// authorizes an event on the same device, or vice versa.
func (s *Service) subscriptionScope(ctx context.Context, tx *sql.Tx, space string) (map[string]api.NodeDetail, error) {
	follow, err := s.ScopeFilter(ctx, tx, "events.subscribe")
	if err != nil {
		return nil, err
	}
	read, err := s.ScopeFilter(ctx, tx, "events.read")
	if err != nil {
		return nil, err
	}
	properties, err := s.ScopeFilter(ctx, tx, "telemetry.read")
	if err != nil && !errors.Is(err, access.ErrDenied) {
		return nil, err
	}
	events, err := s.ScopeFilter(ctx, tx, "telemetry.events")
	if err != nil && !errors.Is(err, access.ErrDenied) {
		return nil, err
	}
	if properties == nil && events == nil {
		return nil, access.ErrDenied
	}
	inventory, err := s.Inventory(ctx, tx, space)
	if err != nil {
		return nil, err
	}
	visible := map[string]api.NodeDetail{}
	for _, n := range inventory {
		scope := nodes.Scope(n.Node)
		if !follow(scope) || !read(scope) {
			continue
		}
		if properties == nil || !properties(scope) {
			n.Schema.Properties = nil
		}
		if events == nil || !events(scope) {
			n.Schema.Events = nil
		}
		if len(n.Schema.Properties)+len(n.Schema.Events) > 0 {
			visible[n.ID] = n
		}
	}
	return visible, nil
}

func (s *Service) MySubscriptions(ctx context.Context, q api.SubscriptionQuery) (api.SubscriptionPage, error) {
	out := api.SubscriptionPage{Items: []api.SubscriptionItem{}}
	err := s.Run(ctx, "events.subscriptions", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if q.Offset < 0 || utf8.RuneCountInString(q.Keyword) > 100 {
			return access.ErrInvalid
		}
		visible, err := s.subscriptionScope(ctx, tx, a.Space)
		if err != nil {
			return err
		}
		keyword := strings.ToLower(strings.TrimSpace(q.Keyword))
		return s.scanSubscriptions(ctx, tx, a, visible, true, func(item api.SubscriptionItem) {
			f := item.Follow
			if f.Enabled {
				out.Active++
			} else {
				out.Pending++
			}
			if keyword != "" && !strings.Contains(strings.ToLower(item.Name+" "+f.NodeID+" "+f.Field), keyword) {
				return
			}
			out.Matched++
			if out.Matched <= q.Offset {
				return
			}
			if len(out.Items) == 12 {
				out.Next = q.Offset + len(out.Items)
				return
			}
			out.Items = append(out.Items, item)
		})
	})
	if err != nil {
		return api.SubscriptionPage{}, err
	}
	return out, nil
}

// The historical delivery itself grants no access. Recheck the field before
// returning a cursor or even indicating that a filter excluded events.
func (s *Service) subscribed(ctx context.Context, tx *sql.Tx, a access.Subject, q api.FeedQuery, out *api.EventPage) error {
	visible, err := s.subscriptionScope(ctx, tx, a.Space)
	if err != nil {
		return err
	}
	ids, err := json.Marshal(q.EventIDs)
	if err != nil {
		return err
	}
	last := int64(math.MaxInt64)
	if q.Before > 0 {
		last = q.Before - 1
	}
	rows, err := tx.QueryContext(ctx, `SELECT f.seq,f.node_id,f.field,
 CASE WHEN ? AND f.kind='event' THEN NULL ELSE f.body END
 FROM event_deliveries d JOIN event_feed f ON f.seq=d.event_seq AND f.space_id=d.space_id AND f.id=d.event_id
 WHERE d.space_id=? AND d.member_id=? AND d.event_seq<=?
 AND (?=0 OR d.event_id IN (SELECT value FROM json_each(?)))
 ORDER BY d.event_seq DESC`, q.AlertsOnly, a.Space, a.Member, last, len(q.EventIDs), string(ids))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var seq int64
		var id, field string
		var raw []byte
		if err := rows.Scan(&seq, &id, &field, &raw); err != nil {
			return err
		}
		n, ok := visible[id]
		if !ok || !hasField(n, field) {
			continue
		}
		if raw == nil {
			out.OtherEvents = true
			continue
		}
		if len(out.Items) == 50 {
			out.Next = out.Items[49].Cursor
			break
		}
		e, err := eventAt(seq, raw)
		if err != nil {
			return err
		}
		if e.NodeID != id || e.Field != field {
			return access.ErrInvalid
		}
		// Only numeric alarm snapshots are included in a subscription
		// summary. Raw device payloads stay on the authorized detail page.
		e.ValueJSON = ""
		out.Items = append(out.Items, e)
	}
	return rows.Err()
}

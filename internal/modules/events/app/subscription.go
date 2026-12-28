package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/Yui100901/matrestra/api"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func fields(n api.NodeDetail) []string {
	list := []string{}
	for _, f := range n.Schema.Properties {
		if f.Type == "number" || f.Type == "integer" {
			list = append(list, "property."+f.Key)
		}
	}
	for _, e := range n.Schema.Events {
		list = append(list, "event."+e.Key)
	}
	return list
}

// Cursor fences new subscriptions against events already recorded, even
// when those events have not reached their delivery worker yet.
func Cursor(ctx context.Context, tx *sql.Tx, space, node string) (int64, error) {
	var n int64
	err := tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(seq),0) FROM event_feed WHERE space_id=? AND node_id=?", space, node).Scan(&n)
	return n, err
}

func (s *Service) Follow(ctx context.Context, v api.Follow) (api.Follow, error) {
	err := s.Run(ctx, "events.follow", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		n, err := s.Resolve(ctx, tx, a.Space, v.NodeID)
		if err != nil {
			return err
		}
		if v.NodeRevision != n.Revision {
			return access.ErrConflict
		}
		if !hasField(n, v.Field) {
			return access.ErrInvalid
		}
		owner, err := s.bind(ctx, tx, a, n.Node, v.Field, "events.subscribe")
		if err != nil {
			return err
		}
		var revision int64
		err = tx.QueryRowContext(ctx, "SELECT revision FROM event_subscriptions WHERE space_id=? AND member_id=? AND node_id=? AND field=?", a.Space, a.Member, n.ID, v.Field).Scan(&revision)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if v.Revision != revision {
			return access.ErrConflict
		}
		v.Revision++
		raw, err := json.Marshal(subscription{v, owner})
		if err != nil {
			return err
		}
		var after int64
		if after, err = Cursor(ctx, tx, a.Space, n.ID); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO event_subscriptions(space_id,node_id,field,member_id,revision,enabled,after_seq,payload) VALUES(?,?,?,?,?,?,?,?)
 ON CONFLICT(space_id,member_id,node_id,field) DO UPDATE SET revision=excluded.revision,enabled=excluded.enabled,after_seq=excluded.after_seq,payload=excluded.payload`,
			a.Space, n.ID, v.Field, a.Member, v.Revision, v.Enabled, after, raw)
		if err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, "events.follow", n.ID)
	})
	if err != nil {
		return api.Follow{}, err
	}
	return v, nil
}

func hasField(n api.NodeDetail, field string) bool {
	for _, v := range fields(n) {
		if v == field {
			return true
		}
	}
	return false
}

func (s *Service) readable(ctx context.Context, tx *sql.Tx, n api.NodeDetail, field string, mine bool) error {
	if !hasField(n, field) {
		return access.ErrInvalid
	}
	point := "events.read"
	if mine {
		point = "events.subscribe"
	}
	for _, c := range checks(n.Node, field, point) {
		if err := s.Demand(ctx, tx, c.Point, c.Target); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) Board(ctx context.Context, in api.NodeRef) (api.EventBoard, error) {
	out := api.EventBoard{Fields: []string{}, Follows: []api.Follow{}, Windows: []api.WindowStatus{}}
	err := s.LocalRead(ctx, "events.board", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		n, err := s.Resolve(ctx, tx, a.Space, in.ID)
		if err != nil {
			return err
		}
		sc := nodes.Scope(n.Node)
		if err = s.Demand(ctx, tx, "events.read", sc); err != nil {
			return err
		}
		allowed := map[string]bool{}
		for _, kind := range []string{"property", "event"} {
			point := "telemetry.read"
			if kind == "event" {
				point = "telemetry.events"
			}
			err := s.Demand(ctx, tx, point, sc)
			if err != nil && !errors.Is(err, access.ErrDenied) {
				return err
			}
			allowed[kind] = err == nil
		}
		for _, field := range fields(n) {
			kind, key, _ := strings.Cut(field, ".")
			if !allowed[kind] {
				continue
			}
			out.Fields = append(out.Fields, field)
			if kind == "property" {
				w, err := window(ctx, tx, a.Space, n.ID, key)
				if err != nil && !errors.Is(err, sql.ErrNoRows) {
					return err
				}
				if err == nil {
					status := w.Window.Status
					if status.Policy.NodeRevision != n.Revision {
						status.State = "changed"
						status.Active = false
					}
					out.Windows = append(out.Windows, status)
				}
			}
			var v api.Follow
			row := tx.QueryRowContext(ctx, "SELECT revision,enabled,payload FROM event_subscriptions WHERE space_id=? AND member_id=? AND node_id=? AND field=?", a.Space, a.Member, n.ID, field)
			var payload []byte
			scanErr := row.Scan(&v.Revision, &v.Enabled, &payload)
			if errors.Is(scanErr, sql.ErrNoRows) {
				continue
			}
			if scanErr != nil {
				return scanErr
			}
			var sub subscription
			if e := json.Unmarshal(payload, &sub); e != nil {
				return e
			}
			v.NodeID, v.NodeRevision, v.Field = n.ID, n.Revision, field
			if v.Enabled {
				ok, e := s.live(ctx, tx, sub.Owner, n.Node, v.Field, "events.subscribe")
				if e != nil {
					return e
				}
				v.Enabled = ok && sub.Follow.NodeRevision == n.Revision
			}
			out.Follows = append(out.Follows, v)
		}
		return nil
	})
	if err != nil {
		return api.EventBoard{}, err
	}
	return out, nil
}

func scanEvent(row interface{ Scan(...any) error }) (api.DeviceEvent, error) {
	var v api.DeviceEvent
	var raw []byte
	var cursor int64
	if err := row.Scan(&cursor, &raw); err != nil {
		return v, err
	}
	return eventAt(cursor, raw)
}

func eventAt(cursor int64, raw []byte) (api.DeviceEvent, error) {
	var v api.DeviceEvent
	if err := json.Unmarshal(raw, &v); err != nil {
		return v, err
	}
	v.Cursor = cursor
	return v, nil
}
func (s *Service) Feed(ctx context.Context, q api.FeedQuery) (api.EventPage, error) {
	out := api.EventPage{Items: []api.DeviceEvent{}}
	err := s.LocalRead(ctx, "events.feed", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if q.Before < 0 || q.AlertsOnly && !q.All || len(q.EventIDs) > 50 || len(q.EventIDs) > 0 && q.Before != 0 {
			return access.ErrInvalid
		}
		for _, id := range q.EventIDs {
			if id == "" || len(id) > 80 || strings.ContainsAny(id, "\r\n") {
				return access.ErrInvalid
			}
		}
		ids := "\n" + strings.Join(q.EventIDs, "\n") + "\n"
		if q.All {
			if !q.Mine || q.NodeID != "" || q.Field != "" {
				return access.ErrInvalid
			}
			return s.subscribed(ctx, tx, a, q, ids, &out)
		}
		n, err := s.Resolve(ctx, tx, a.Space, q.NodeID)
		if err != nil {
			return err
		}
		if err = s.readable(ctx, tx, n, q.Field, q.Mine); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT f.seq,f.body FROM event_feed f
 WHERE f.space_id=? AND f.node_id=? AND f.field=? AND (?=0 OR f.seq<?)
 AND (?=0 OR EXISTS(SELECT 1 FROM event_deliveries d WHERE d.space_id=f.space_id AND d.event_id=f.id AND d.member_id=?))
 AND (?=0 OR instr(?,char(10)||f.id||char(10))>0)
 ORDER BY f.seq DESC LIMIT 51`, a.Space, n.ID, q.Field, q.Before, q.Before, q.Mine, a.Member, len(q.EventIDs), ids)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			if len(out.Items) == 50 {
				out.Next = out.Items[49].Cursor
				break
			}
			event, err := scanEvent(rows)
			if err != nil {
				return err
			}
			out.Items = append(out.Items, event)
		}
		return rows.Err()
	})
	if err != nil {
		return api.EventPage{}, err
	}
	return out, nil
}

func (s *Service) deliver(ctx context.Context, tx *sql.Tx, m work.Message) error {
	e, err := scanEvent(tx.QueryRowContext(ctx, "SELECT seq,body FROM event_feed WHERE space_id=? AND id=?", m.Space, m.ID))
	if err != nil {
		return err
	}
	n, err := s.Resolve(ctx, tx, m.Space, e.NodeID)
	if errors.Is(err, access.ErrDenied) {
		return nil
	}
	if err != nil {
		return err
	}
	if n.Revision != e.NodeRevision || e.NodeID != m.Target {
		return nil
	}
	current := e.Kind == "event"
	if e.PolicyRevision > 0 {
		w, err := window(ctx, tx, m.Space, n.ID, strings.TrimPrefix(e.Field, "property."))
		if err != nil {
			return err
		}
		status := w.Window.Status
		// Keep the historical notification even if a newer observation has
		// already superseded this alarm before the worker drains the outbox.
		current = (e.Kind == "sustained" && status.State == "active" && status.Cycle == e.Cycle) ||
			(e.Kind == "recovery" && status.State == "normal" && w.Window.Recovered == e.Cycle)
		p := status.Policy
		if !p.Enabled || p.Revision != e.PolicyRevision {
			return nil
		}
		ok, err := s.live(ctx, tx, w.Owner, n.Node, e.Field, "events.manage")
		if err != nil || !ok {
			return err
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT payload FROM event_subscriptions WHERE space_id=? AND node_id=? AND field=? AND enabled=1 AND after_seq<?`, m.Space, n.ID, e.Field, e.Cursor)
	if err != nil {
		return err
	}
	var subscriptions []subscription
	for rows.Next() {
		var raw []byte
		var x subscription
		if err = rows.Scan(&raw); err != nil {
			rows.Close()
			return err
		}
		if err = json.Unmarshal(raw, &x); err != nil {
			rows.Close()
			return err
		}
		subscriptions = append(subscriptions, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, x := range subscriptions {
		if x.Follow.NodeRevision != n.Revision {
			continue
		}
		valid, err := s.live(ctx, tx, x.Owner, n.Node, x.Follow.Field, "events.subscribe")
		if err != nil {
			return err
		}
		if !valid {
			continue
		}
		a := x.Owner.Actor
		_, err = tx.ExecContext(ctx, "INSERT INTO event_deliveries(space_id,member_id,event_id,revision,event_seq) VALUES(?,?,?,?,?)", m.Space, a.Member, m.ID, x.Follow.Revision, e.Cursor)
		if err != nil {
			return err
		}
		if s.Notify != nil {
			if err = s.Notify(ctx, tx, a, n.Node, e); err != nil && !errors.Is(err, access.ErrDenied) && !errors.Is(err, work.ErrUnavailable) {
				return err
			}
		}
	}
	if current && s.Automate != nil && s.Bus.Now().UnixMilli() < e.FreshUntil {
		return s.Automate(ctx, tx, m.Space, n.Node, e)
	}
	return nil
}

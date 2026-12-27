package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Only a module stop (including the authority reset on restore) preserves
// the last enabled payload and advances the SQL revision by one. A manual
// opt-out writes its own disabled payload. No delivery history is needed.
func stopped(raw []byte, revision int64, id, field string, window bool, a access.Subject) (api.StoppedEvent, bool, error) {
	var out api.StoppedEvent
	if window {
		var w watcher
		if err := json.Unmarshal(raw, &w); err != nil {
			return out, false, err
		}
		p := w.Window.Status.Policy
		if !p.Enabled || revision != p.Revision+1 || p.NodeID != id || "property."+p.Key != field {
			return out, false, nil
		}
		p.Enabled, p.Revision = false, revision
		out.Window = &p
	} else {
		var v subscription
		if err := json.Unmarshal(raw, &v); err != nil {
			return out, false, err
		}
		f, owner := v.Follow, v.Owner.Actor
		if !f.Enabled || revision != f.Revision+1 || f.NodeID != id || f.Field != field || owner.Space != a.Space || owner.Member != a.Member || owner.Person != a.Person || owner.Principal != a.Principal {
			return out, false, nil
		}
		f.Enabled, f.Revision = false, revision
		out.Follow = &f
	}
	return out, true, nil
}

// Recovery never restores authority. Each choice goes through Configure or
// Follow, which bind the caller's current grants and check both revisions.
func (s *Service) Recovery(ctx context.Context, q api.EventRecoveryQuery) (api.EventRecoveryPage, error) {
	if q.Offset < 0 {
		return api.EventRecoveryPage{}, access.ErrInvalid
	}
	out := api.EventRecoveryPage{Items: []api.StoppedEvent{}}
	err := s.Run(ctx, "events.recovery", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if err := s.Bus.Require(ctx, tx, "events"); err != nil {
			return err
		}
		lookup, err := s.GrantLookup(ctx, tx, a)
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT node_id, 'property.'||field AS target, revision, payload, 1 AS is_window FROM event_windows
 WHERE space_id=? AND enabled=0
 UNION ALL SELECT node_id,field,revision,payload,0 FROM event_subscriptions
 WHERE space_id=? AND member_id=? AND enabled=0
 ORDER BY node_id, target, is_window DESC`, a.Space, a.Space, a.Member)
		if err != nil {
			return err
		}
		defer rows.Close()
		var last string
		var n api.NodeDetail
		for rows.Next() {
			var id, field string
			var rev int64
			var raw []byte
			var isWindow bool
			if err := rows.Scan(&id, &field, &rev, &raw, &isWindow); err != nil {
				return err
			}
			if last != id {
				last = id
				n, err = s.Resolve(ctx, tx, a.Space, id)
				if errors.Is(err, access.ErrDenied) {
					n = api.NodeDetail{}
					continue
				}
				if err != nil {
					return err
				}
			}
			if n.ID != id || !hasField(n, field) {
				continue
			}
			point := "events.subscribe"
			if isWindow {
				point = "events.manage"
			}
			if _, err := lookup(tx, checks(n.Node, field, point)...); errors.Is(err, access.ErrDenied) {
				continue
			} else if err != nil {
				return err
			}
			item, ok, err := stopped(raw, rev, id, field, isWindow, a)
			if err != nil {
				return err
			}
			if !ok {
				continue
			}
			if q.Offset > 0 {
				q.Offset--
				continue
			}
			if len(out.Items) == 12 {
				out.More = true
				break
			}
			item.Name, item.CurrentRevision = n.Name, n.Revision
			out.Items = append(out.Items, item)
		}
		return rows.Err()
	})
	if err != nil {
		return api.EventRecoveryPage{}, err
	}
	return out, nil
}

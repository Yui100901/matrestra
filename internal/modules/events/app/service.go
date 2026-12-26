// Package app processes trusted device observations. Recording an event and
// delivering it are separate transactions joined by the platform outbox.
package app

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/events/domain"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type Service struct {
	access.Runtime
	Inventory func(context.Context, *sql.Tx, string) ([]api.NodeDetail, error)
	Resolve   func(context.Context, *sql.Tx, string, string) (api.NodeDetail, error)
	Notify    func(context.Context, *sql.Tx, access.Subject, api.Node, api.DeviceEvent) error
	Automate  func(context.Context, *sql.Tx, string, api.Node, api.DeviceEvent) error
}
type authority struct {
	Actor access.Subject
	Stamp []byte
}
type watcher struct {
	Window domain.Window
	Owner  authority
}
type subscription struct {
	Follow api.Follow
	Owner  authority
}

func checks(n api.Node, field, point string) []access.ObjectCheck {
	data := "telemetry.read"
	if strings.HasPrefix(field, "event.") {
		data = "telemetry.events"
	}
	scope := nodes.Scope(n)
	return []access.ObjectCheck{{Point: "events.read", Target: scope}, {Point: data, Target: scope}, {Point: point, Target: scope}}
}

// RequireSubscription checks the rule owner independently of any human inbox.
func (s *Service) RequireSubscription(ctx context.Context, tx *sql.Tx, a access.Subject, n api.Node, field string) error {
	for _, v := range checks(n, field, "events.subscribe") {
		if err := s.Background(ctx, tx, a, v.Point, v.Target); err != nil {
			return err
		}
	}
	return nil
}
func (s *Service) bind(ctx context.Context, tx *sql.Tx, a access.Subject, n api.Node, field, point string) (authority, error) {
	c := checks(n, field, point)
	for _, v := range c {
		if err := s.Demand(ctx, tx, v.Point, v.Target); err != nil {
			return authority{}, err
		}
	}
	stamp, err := s.GrantStamp(ctx, tx, a, c...)
	return authority{Actor: a, Stamp: []byte(stamp)}, err
}
func (s *Service) live(ctx context.Context, tx *sql.Tx, u authority, n api.Node, field, point string) (bool, error) {
	c := checks(n, field, point)
	for _, v := range c {
		if err := s.Background(ctx, tx, u.Actor, v.Point, v.Target); err != nil {
			if errors.Is(err, access.ErrDenied) {
				return false, nil
			}
			return false, err
		}
	}
	stamp, err := s.GrantStamp(ctx, tx, u.Actor, c...)
	if errors.Is(err, access.ErrDenied) {
		return false, nil
	}
	return err == nil && bytes.Equal(u.Stamp, []byte(stamp)), err
}
func decodeWindow(data []byte, revision int64, enabled bool) (watcher, error) {
	var w watcher
	if err := json.Unmarshal(data, &w); err != nil {
		return w, err
	}
	if !enabled {
		p := w.Window.Status.Policy
		p.Enabled = false
		p.Revision = revision
		w.Window = domain.New(p)
	}
	return w, nil
}
func window(ctx context.Context, tx *sql.Tx, space, node, key string) (watcher, error) {
	var raw []byte
	var revision int64
	var enabled bool
	err := tx.QueryRowContext(ctx, "SELECT payload,revision,enabled FROM event_windows WHERE space_id=? AND node_id=? AND field=?", space, node, key).Scan(&raw, &revision, &enabled)
	if err != nil {
		return watcher{}, err
	}
	return decodeWindow(raw, revision, enabled)
}
func storeWindow(ctx context.Context, tx *sql.Tx, space string, w watcher) error {
	raw, err := json.Marshal(w)
	if err != nil {
		return err
	}
	p := w.Window.Status.Policy
	_, err = tx.ExecContext(ctx, `INSERT INTO event_windows(space_id,node_id,field,revision,enabled,next_at,payload) VALUES(?,?,?,?,?,?,?)
 ON CONFLICT(space_id,node_id,field) DO UPDATE SET revision=excluded.revision,enabled=excluded.enabled,next_at=excluded.next_at,payload=excluded.payload`,
		space, p.NodeID, p.Key, p.Revision, p.Enabled, w.Window.Status.NextAt, raw)
	return err
}
func (s *Service) Configure(ctx context.Context, p api.Window) (api.WindowStatus, error) {
	var out api.WindowStatus
	err := s.Run(ctx, "events.configure", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		n, err := s.Resolve(ctx, tx, a.Space, p.NodeID)
		if err != nil {
			return err
		}
		owner, err := s.bind(ctx, tx, a, n.Node, "property."+p.Key, "events.manage")
		if err != nil {
			return err
		}
		if p.NodeRevision != n.Revision {
			return access.ErrConflict
		}
		var ok bool
		for _, f := range n.Schema.Properties {
			if domain.Valid(p, f) {
				ok = true
				break
			}
		}
		if !ok {
			return access.ErrInvalid
		}
		current, err := window(ctx, tx, a.Space, n.ID, p.Key)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if p.Revision != current.Window.Status.Policy.Revision {
			return access.ErrConflict
		}
		p.Revision++
		w := watcher{Window: domain.New(p), Owner: owner}
		if err := storeWindow(ctx, tx, a.Space, w); err != nil {
			return err
		}
		out = w.Window.Status
		return s.Audit(ctx, tx, a, "events.configure", n.ID)
	})
	if err != nil {
		return api.WindowStatus{}, err
	}
	return out, nil
}

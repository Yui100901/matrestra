package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Yui100901/matrestra/api"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// DeliveryStamp is for delayed consumers of an already delivered event.
// Re-read the original subscription instead of trusting a historical notice.
func (s *Service) DeliveryStamp(ctx context.Context, tx *sql.Tx, a access.Subject, node, id string) (string, error) {
	if err := s.Bus.Require(ctx, tx, "events"); err != nil {
		return "", err
	}
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT u.payload FROM event_feed f
 JOIN event_deliveries d ON d.space_id=f.space_id AND d.event_id=f.id
 JOIN event_subscriptions u ON u.space_id=f.space_id AND u.member_id=d.member_id AND u.node_id=f.node_id AND u.field=f.field
 WHERE f.space_id=? AND f.id=? AND f.node_id=? AND d.member_id=? AND u.enabled=1 AND d.revision=u.revision`, a.Space, id, node, a.Member).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return "", access.ErrDenied
	}
	if err != nil {
		return "", err
	}
	var x subscription
	if err = json.Unmarshal(raw, &x); err != nil {
		return "", err
	}
	n, err := s.Resolve(ctx, tx, a.Space, node)
	if err != nil {
		return "", err
	}
	if x.Owner.Actor != a || n.Revision != x.Follow.NodeRevision {
		return "", access.ErrDenied
	}
	ok, err := s.live(ctx, tx, x.Owner, n.Node, x.Follow.Field, "events.subscribe")
	if err != nil {
		return "", err
	}
	if !ok {
		return "", access.ErrDenied
	}
	notice := access.ObjectCheck{Point: "notices.read", Target: nodes.Scope(n.Node)}
	return s.GrantStamp(ctx, tx, a, append(checks(n.Node, x.Follow.Field, "events.subscribe"), notice)...)
}

// SignalEvent resolves an existing event for a graph notification. No user
// input can substitute a different event, recipient or notification body.
func (s *Service) SignalEvent(ctx context.Context, tx *sql.Tx, space string, n api.Node, key, record string) (api.DeviceEvent, error) {
	e, err := scanEvent(tx.QueryRowContext(ctx, `SELECT seq,body FROM event_feed
 WHERE space_id=? AND node_id=? AND field=? AND record_id=? AND kind='event'`, space, n.ID, "event."+key, record))
	if errors.Is(err, sql.ErrNoRows) || err == nil && (e.NodeRevision != n.Revision || e.Capability != n.Version || e.RecordID != record) {
		return api.DeviceEvent{}, access.ErrConflict
	}
	e.ValueJSON = ""
	return e, err
}

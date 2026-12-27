package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/protocol/device"
)

// Link is constructed by a trusted stream adapter, never decoded from the
// device payload. ID identifies a socket or a live broker bridge. Peer pins a
// native socket to the first authenticated principal. Match constrains topics
// after signature verification, before any message can be consumed.
type Link struct {
	Channel, ID, Peer string
	Bound             bool
	Match             func(device.Request) bool
}

func (s *Service) ExchangeStream(ctx context.Context, packet []byte, effect Effect, link Link) (device.Response, error) {
	if link.ID == "" || (link.Channel != "wss" && link.Channel != "mqtt") || link.Channel == "mqtt" && link.Match == nil {
		return device.Reply(s.Bus.Now(), device.Request{}, device.Denied), nil
	}
	return s.exchange(ctx, packet, effect, link)
}

// StreamReady never renews the session or a commercial lease. A stale
// connection cannot stay attached after a kick, replacement or module pause.
func (s *Service) StreamReady(ctx context.Context, channel, link string) bool {
	if channel != "wss" && channel != "mqtt" {
		return false
	}
	tx, err := s.Bus.DB.Read().BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return false
	}
	defer tx.Rollback()
	if s.Bus.Require(ctx, tx, "identity") != nil || s.Bus.Require(ctx, tx, channel) != nil {
		return false
	}
	if link == "" {
		return true
	}
	var one int
	return tx.QueryRowContext(ctx, `SELECT 1 FROM device_sessions
 WHERE channel=? AND link=? AND ended_at IS NULL AND detached_at=0 AND idle_until>? LIMIT 1`, channel, link, s.Bus.Now().UnixMilli()).Scan(&one) == nil
}

// MQTTConnections counts live sessions for the installation-level bridge
// impact preview. No identities or space metadata leave this service.
func (s *Service) MQTTConnections(ctx context.Context, tx *sql.Tx) (int, error) {
	var count int
	err := tx.QueryRowContext(ctx, "SELECT count(*) FROM device_sessions WHERE channel='mqtt' AND ended_at IS NULL AND detached_at=0 AND idle_until>?", s.Bus.Now().UnixMilli()).Scan(&count)
	return count, err
}

// Detach changes transport availability only. The current generation is
// replaced through a new proof. A delayed close never detaches its successor.
// An empty link is reserved for recovery before accepting any new streams.
func (s *Service) Detach(ctx context.Context, channel, link string) error {
	if channel != "wss" && channel != "mqtt" {
		return device.ErrInvalid
	}
	return s.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE device_sessions SET detached_at=? WHERE channel=? AND (?='' OR link=?) AND ended_at IS NULL AND detached_at=0`, s.Bus.Now().UnixMilli(), channel, link, link)
		return err
	})
}

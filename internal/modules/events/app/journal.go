package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/events/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Tail and Next accept only pre-authorized topics. Seek separately by the
// covering topic index so traffic from other instances cannot starve a reader.
// The caller must re-resolve the subscription on each transaction.
func (s *Service) Tail(ctx context.Context, tx *sql.Tx, space string, topics []contract.Topic) (int64, error) {
	if len(topics) == 0 {
		return 0, access.ErrDenied
	}
	if err := s.Bus.Require(ctx, tx, "events"); err != nil {
		return 0, err
	}
	raw, err := json.Marshal(topics)
	if err != nil {
		return 0, err
	}
	var seq int64
	err = tx.QueryRowContext(ctx, `SELECT COALESCE(max((SELECT max(seq) FROM event_feed
 WHERE space_id=? AND node_id=json_extract(t.value,'$.node') AND field=json_extract(t.value,'$.field'))),0) FROM json_each(?) AS t`, space, string(raw)).Scan(&seq)
	return seq, err
}

func (s *Service) Next(ctx context.Context, tx *sql.Tx, space string, topics []contract.Topic, after int64) (*api.DeviceEvent, error) {
	if after < 0 || len(topics) == 0 {
		return nil, access.ErrDenied
	}
	if err := s.Bus.Require(ctx, tx, "events"); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(topics)
	if err != nil {
		return nil, err
	}
	e, err := scanEvent(tx.QueryRowContext(ctx, `SELECT seq,body FROM event_feed WHERE space_id=? AND seq=(
 SELECT min((SELECT min(seq) FROM event_feed WHERE space_id=? AND node_id=json_extract(t.value,'$.node')
 AND field=json_extract(t.value,'$.field') AND seq>?)) FROM json_each(?) AS t)`, space, space, after, string(raw)))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if e.PolicyRevision > 0 {
		n, err := s.Resolve(ctx, tx, space, e.NodeID)
		if err != nil {
			return nil, err
		}
		w, err := window(ctx, tx, space, n.ID, strings.TrimPrefix(e.Field, "property."))
		if err != nil {
			return nil, err
		}
		p := w.Window.Status.Policy
		if !p.Enabled || p.Revision != e.PolicyRevision || p.NodeRevision != n.Revision {
			return nil, access.ErrConflict
		}
		live, err := s.live(ctx, tx, w.Owner, n.Node, e.Field, "events.manage")
		if err != nil {
			return nil, err
		}
		if !live {
			return nil, access.ErrDenied
		}
	}
	return &e, nil
}

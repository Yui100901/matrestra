package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"math"

	"github.com/Yui100901/matrestra/api"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type Service struct {
	access.Runtime
	Resolve func(context.Context, *sql.Tx, string, string) (api.NodeDetail, error)
}

// Notify runs in the subscription consumer's transaction. Only the calling
// adapter supplies the recipient, after checking its live subscription.
func (s *Service) Notify(ctx context.Context, tx *sql.Tx, a access.Subject, n api.Node, e api.DeviceEvent) error {
	_, err := s.NotifyOnce(ctx, tx, a, n, e)
	return err
}

// NotifyOnce shares the inbox's per-recipient event key with normal
// subscriptions. Overlapping graph windows cannot duplicate this notice.
func (s *Service) NotifyOnce(ctx context.Context, tx *sql.Tx, a access.Subject, n api.Node, e api.DeviceEvent) (bool, error) {
	if err := s.Bus.Require(ctx, tx, "notices"); err != nil {
		return false, err
	}
	if err := s.Background(ctx, tx, a, "notices.read", nodes.Scope(n)); err != nil {
		return false, err
	}
	if e.NodeID != n.ID || e.NodeRevision != n.Revision {
		return false, access.ErrConflict
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO member_notices(id,space_id,member_id,node_id,event_id,field,kind,at,read_at)
 VALUES(?,?,?,?,?,?,?,?,0) ON CONFLICT(space_id,member_id,event_id) DO NOTHING`, rand.Text(), a.Space, a.Member, n.ID, e.ID, e.Field, e.Kind, e.At)
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	return count == 1, err
}

func (s *Service) authorize(ctx context.Context, tx *sql.Tx, a access.Subject, id string) error {
	n, err := s.Resolve(ctx, tx, a.Space, id)
	if err != nil {
		return err
	}
	return s.Demand(ctx, tx, "notices.read", nodes.Scope(n.Node))
}
func (s *Service) List(ctx context.Context, q api.NoticeQuery) (api.NoticeList, error) {
	out := api.NoticeList{Items: []api.Notice{}}
	err := s.Run(ctx, "notices.list", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if q.Before < 0 || q.All && q.NodeID != "" {
			return access.ErrInvalid
		}
		last := int64(math.MaxInt64)
		if q.Before > 0 {
			last = q.Before - 1
		}
		var rows *sql.Rows
		var err error
		var allow access.Filter
		if q.All {
			allow, err = s.ScopeFilter(ctx, tx, "notices.read")
			if err != nil {
				return err
			}
			if q.Unread {
				rows, err = tx.QueryContext(ctx, `SELECT seq,id,node_id,event_id,field,kind,at,read_at FROM member_notices
 WHERE space_id=? AND member_id=? AND read_at=0 AND seq<=? ORDER BY seq DESC`, a.Space, a.Member, last)
			} else {
				rows, err = tx.QueryContext(ctx, `SELECT seq,id,node_id,event_id,field,kind,at,read_at FROM member_notices
 WHERE space_id=? AND member_id=? AND seq<=? ORDER BY seq DESC`, a.Space, a.Member, last)
			}
		} else {
			if err := s.authorize(ctx, tx, a, q.NodeID); err != nil {
				return err
			}
			rows, err = tx.QueryContext(ctx, `SELECT seq,id,node_id,event_id,field,kind,at,read_at FROM member_notices
 WHERE space_id=? AND member_id=? AND node_id=? AND (?=0 OR read_at=0) AND seq<=? ORDER BY seq DESC LIMIT 51`, a.Space, a.Member, q.NodeID, q.Unread, last)
		}
		if err != nil {
			return err
		}
		defer rows.Close()
		// Never count inaccessible rows towards the page or its continuation.
		visible := map[string]bool{}
		for rows.Next() {
			var n api.Notice
			if err := rows.Scan(&n.Cursor, &n.ID, &n.NodeID, &n.EventID, &n.Field, &n.Kind, &n.At, &n.ReadAt); err != nil {
				return err
			}
			if q.All {
				if _, ok := visible[n.NodeID]; !ok {
					node, e := s.Resolve(ctx, tx, a.Space, n.NodeID)
					if e != nil && !errors.Is(e, access.ErrDenied) {
						return e
					}
					visible[n.NodeID] = e == nil && allow(nodes.Scope(node.Node))
				}
				if !visible[n.NodeID] {
					continue
				}
			}
			if len(out.Items) == 50 {
				out.Next = out.Items[49].Cursor
				break
			}
			out.Items = append(out.Items, n)
		}
		return rows.Err()
	})
	if err != nil {
		return api.NoticeList{}, err
	}
	return out, nil
}

func (s *Service) Read(ctx context.Context, q api.MarkNotice) (api.Notice, error) {
	var n api.Notice
	err := s.Run(ctx, "notices.read", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if err := s.authorize(ctx, tx, a, q.NodeID); err != nil {
			return err
		}
		err := tx.QueryRowContext(ctx, `SELECT seq,id,node_id,event_id,field,kind,at,read_at FROM member_notices
 WHERE space_id=? AND member_id=? AND node_id=? AND id=?`, a.Space, a.Member, q.NodeID, q.ID).Scan(&n.Cursor, &n.ID, &n.NodeID, &n.EventID, &n.Field, &n.Kind, &n.At, &n.ReadAt)
		if errors.Is(err, sql.ErrNoRows) {
			return access.ErrDenied
		}
		if err != nil || n.ReadAt != 0 {
			return err
		}
		n.ReadAt = s.Bus.Now().UnixMilli()
		_, err = tx.ExecContext(ctx, "UPDATE member_notices SET read_at=? WHERE space_id=? AND member_id=? AND node_id=? AND id=?", n.ReadAt, a.Space, a.Member, q.NodeID, q.ID)
		return err
	})
	if err != nil {
		return api.Notice{}, err
	}
	return n, nil
}

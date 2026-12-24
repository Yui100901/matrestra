package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"time"

	"github.com/Yui100901/matrestra/api"
	events "github.com/Yui100901/matrestra/internal/modules/events/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/protocol/control"
)

var ErrResync = errors.New("subscription must resynchronize")

type Subscription struct {
	GrantID, Cursor string
	position        int64
}

func topics(v Access) []events.Topic {
	var out []events.Topic
	for _, source := range v.Exposure.Sources {
		if source.Subscribe {
			out = append(out, events.Topic{NodeID: source.Node.ID, Field: source.Name})
		}
	}
	return out
}

// Replaying a record reuses its opaque bookmark. A cursor only identifies
// a position. It never replaces the live token and scope checks.
func (s *Service) bookmark(ctx context.Context, tx *sql.Tx, sub *Subscription) error {
	now := s.Bus.Now()
	if _, err := tx.ExecContext(ctx, `DELETE FROM client_bookmarks WHERE expires_at<=?`, now.UnixMilli()); err != nil {
		return err
	}
	if err := tx.QueryRowContext(ctx, `INSERT INTO client_bookmarks(id,grant_id,position,expires_at) VALUES(?,?,?,?)
 ON CONFLICT(grant_id,position) DO UPDATE SET expires_at=excluded.expires_at RETURNING id`,
		rand.Text(), sub.GrantID, sub.position, now.Add(30*time.Minute).UnixMilli()).Scan(&sub.Cursor); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM client_bookmarks WHERE grant_id=? AND position <= (
 SELECT position FROM client_bookmarks WHERE grant_id=? ORDER BY position DESC LIMIT 1 OFFSET 4096)`, sub.GrantID, sub.GrantID)
	return err
}

// Subscribe without a cursor starts at the current tail. Establish the
// stream before reading properties to avoid a snapshot/subscription gap.
func (s *Service) Subscribe(ctx context.Context, token, cursor string) (Subscription, error) {
	var sub Subscription
	err := s.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		v, err := s.Access(ctx, tx, token)
		if err != nil {
			return err
		}
		if s.Journal == nil || len(v.Scope.Events) == 0 {
			return access.ErrDenied
		}
		sub.GrantID = v.Client.GrantID
		if cursor != "" {
			var grant string
			err := tx.QueryRowContext(ctx, `SELECT grant_id,position FROM client_bookmarks WHERE id=? AND expires_at>?`, cursor, s.Bus.Now().UnixMilli()).Scan(&grant, &sub.position)
			if errors.Is(err, sql.ErrNoRows) {
				return ErrResync
			}
			if err != nil {
				return err
			}
			if grant != sub.GrantID {
				return access.ErrDenied
			}
			if err := s.Bus.Require(ctx, tx, "events"); err != nil {
				return exposed(err)
			}
		} else {
			sub.position, err = s.Journal.Tail(ctx, tx, v.Client.Space, topics(v))
			if err != nil {
				return exposed(err)
			}
		}
		return s.bookmark(ctx, tx, &sub)
	})
	if err != nil {
		return Subscription{}, err
	}
	return sub, nil
}

func (s *Service) next(ctx context.Context, tx *sql.Tx, v Access, sub Subscription) (*api.DeviceEvent, error) {
	if s.Journal == nil || v.Client.GrantID != sub.GrantID || len(v.Scope.Events) == 0 {
		return nil, access.ErrDenied
	}
	e, err := s.Journal.Next(ctx, tx, v.Client.Space, topics(v), sub.position)
	if errors.Is(err, access.ErrConflict) {
		return nil, ErrResync
	}
	return e, exposed(err)
}

// Poll releases the reader between probes. Only a ready event acquires the
// writer. Recheck authorization and resolve the event again in that snapshot.
// Never retain a transaction while writing to a slow network connection.
func (s *Service) Poll(ctx context.Context, token string, sub Subscription) (Subscription, *control.Event, error) {
	var ready bool
	err := s.readScope(ctx, token, func(tx *sql.Tx, v Access) error {
		e, err := s.next(ctx, tx, v, sub)
		ready = e != nil
		return err
	})
	if err != nil || !ready {
		return sub, nil, err
	}
	var event *control.Event
	err = s.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		v, err := s.Access(ctx, tx, token)
		if err != nil {
			return err
		}
		e, err := s.next(ctx, tx, v, sub)
		if err != nil {
			return err
		}
		if e == nil || e.Cursor <= sub.position {
			return ErrResync
		}
		for _, src := range v.Exposure.Sources {
			if src.Subscribe && src.Node.ID == e.NodeID && src.Name == e.Field {
				if e.NodeRevision != src.Node.Revision || e.Capability != src.Node.Version {
					return ErrResync
				}
				event = &control.Event{Role: src.Role, Index: src.Index, Field: src.Name, Kind: e.Kind, At: e.At, SampledAt: e.SampledAt, Stale: e.FreshUntil <= s.Bus.Now().UnixMilli()}
				sub.position = e.Cursor
				return s.bookmark(ctx, tx, &sub)
			}
		}
		return access.ErrDenied
	})
	if err != nil {
		return Subscription{}, nil, err
	}
	return sub, event, nil
}

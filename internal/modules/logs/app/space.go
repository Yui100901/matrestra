package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

// SpaceHooks covers both viewer cursors and automatic followers. Removing the
// last reader cancels the remote tail and releases its private buffer.
func (s *Service) SpaceHooks() module.SpaceHooks {
	return module.SpaceHooks{
		Inspect: func(_ context.Context, _ *sql.Tx, space string, now int64) (api.SpaceWork, error) {
			s.pool.Lock()
			defer s.pool.Unlock()
			var summary api.SpaceWork
			for _, sub := range s.pool.readers {
				if sub.window.collection.Actor.Space == space && sub.expires.UnixMilli() > now {
					summary.Subscriptions++
				}
			}
			return summary, nil
		},
		Pause: func(_ context.Context, _ *sql.Tx, space string, _ int64) error {
			s.pool.Lock()
			defer s.pool.Unlock()
			for token, sub := range s.pool.readers {
				if sub.window.collection.Actor.Space == space {
					s.pool.remove(token)
				}
			}
			return nil
		},
	}
}

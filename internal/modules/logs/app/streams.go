package app

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
	"unicode"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/logs/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// ErrOffline is set only when a provider could not reach its target.
var ErrOffline = errors.New("log target unavailable")

func (s *Service) live(ctx context.Context, tx *sql.Tx, space, id string) (Collection, error) {
	if err := s.Bus.RequireSpace(ctx, tx, space); err != nil {
		return Collection{}, err
	}
	c, err := get(ctx, tx, space, id)
	if err != nil {
		return c, err
	}
	p, err := s.provider(ctx, tx, c.Source.Kind)
	if err != nil {
		return c, err
	}
	for i, m := range []string{"logs", p.Module} {
		c.Generations[i], err = s.Bus.Generation(ctx, tx, m)
		if err != nil {
			return c, access.ErrDenied
		}
	}
	return c, nil
}

func (s *Service) viewer(ctx context.Context, tx *sql.Tx, c Collection, filtered, export bool) (string, error) {
	p, err := s.provider(ctx, tx, c.Source.Kind)
	if err != nil {
		return "", err
	}
	resources, err := p.checks(ctx, tx, c.Actor.Space, c.Source)
	if err != nil {
		return "", access.ErrDenied
	}
	sc := contract.Scope(c.Source)
	checks := append([]access.ObjectCheck{{Point: "logs.read", Target: sc}}, resources...)
	if filtered {
		checks = append(checks, access.ObjectCheck{Point: "logs.filter", Target: sc})
	}
	if export {
		if err := s.Demand(ctx, tx, "logs.export", sc); err != nil {
			return "", err
		}
	}
	stamp, err := s.StreamStamp(ctx, tx, checks...)
	if err != nil {
		return "", err
	}
	return stamp, s.collectible(ctx, tx, c)
}

func (s *Service) Open(ctx context.Context, in api.LogRequest) (api.LogCursor, error) {
	var c Collection
	var actor access.Subject
	var stamp string
	var cursor api.LogCursor
	err := s.Run(ctx, "logs.open", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		c, err = s.live(ctx, tx, a.Space, in.ID)
		if err != nil {
			return err
		}
		actor = a
		stamp, err = s.viewer(ctx, tx, c, in.Filter != "", false)
		if err != nil {
			return err
		}
		if c.Source.Revision != in.Revision {
			return access.ErrConflict
		}
		if len(in.Filter) > 128 || strings.IndexFunc(in.Filter, unicode.IsControl) >= 0 || (in.Position != "start" && in.Position != "tail") {
			return access.ErrInvalid
		}
		if err = s.Audit(ctx, tx, a, "logs.open", c.Source.ID); err != nil {
			return err
		}
		cursor, err = s.pool.open(s.Bus.Now(), c, actor, stamp, in)
		return err
	})
	if err != nil {
		if cursor.Token != "" {
			s.pool.Lock()
			s.pool.remove(cursor.Token)
			s.pool.Unlock()
		}
		return api.LogCursor{}, err
	}
	return cursor, nil
}

func (s *Service) Close(ctx context.Context, in api.LogCursor) error {
	return s.Run(ctx, "logs.close", "", func(_ context.Context, _ *sql.Tx, a access.Subject) error {
		sub := s.pool.find(s.Bus.Now(), in.Token, a)
		if sub != nil {
			s.pool.drop(in.Token, sub)
		}
		return nil
	})
}
func (s *Service) Poll(ctx context.Context, in api.LogCursor) (api.LogPage, error) {
	return s.read(ctx, in, "poll")
}
func (s *Service) Export(ctx context.Context, in api.LogCursor) (api.LogPage, error) {
	return s.read(ctx, in, "export")
}

func (s *Service) Renew(ctx context.Context, in api.LogCursor) error {
	_, err := s.read(ctx, in, "renew")
	return err
}

func (s *Service) read(ctx context.Context, in api.LogCursor, mode string) (api.LogPage, error) {
	export := mode == "export"
	var sub *subscription
	var page api.LogPage
	action := "logs.poll"
	if export {
		action = "logs.export"
	}
	var sampledAt int64
	var outcome string
	validate := func(deliver bool) error {
		return s.Run(ctx, action, "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
			live := s.pool.find(s.Bus.Now(), in.Token, a)
			if live == nil || sub != nil && live != sub {
				return access.ErrDenied
			}
			sub = live
			c, err := s.live(ctx, tx, a.Space, sub.window.collection.Source.ID)
			if err != nil || c != sub.window.collection {
				return access.ErrDenied
			}
			stamp, err := s.viewer(ctx, tx, c, sub.filter != "", export)
			if err != nil || stamp != sub.stamp {
				return access.ErrDenied
			}
			if outcome != "" {
				err = recordAttempt(ctx, tx, c, sampledAt, outcome)
				if err != nil {
					return err
				}
			}
			if deliver {
				page, err = s.pool.page(sub, in, export)
				if err == nil && export {
					return s.Audit(ctx, tx, a, action, c.Source.ID)
				}
			}
			return err
		})
	}
	err := validate(false)
	if err == nil && mode == "renew" {
		return api.LogPage{}, nil
	}
	if err == nil {
		w := sub.window
		c := w.collection
		sampledAt, outcome, err = s.pullSource(ctx, w, c)
	}
	if err == nil {
		err = validate(true)
	} else if outcome != "" {
		if recheck := validate(false); recheck != nil {
			err = recheck
		}
	}
	if err != nil {
		if sub != nil && errors.Is(err, access.ErrDenied) && !export {
			s.pool.drop(in.Token, sub)
		}
		return api.LogPage{}, err
	}
	return page, nil
}

// Cleanup releases orphaned subscriptions and
// invalidates the shared cache when the source or its authority goes away.
func (s *Service) RunCleanup(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			s.pool.Lock()
			for id := range s.pool.readers {
				s.pool.remove(id)
			}
			s.pool.Unlock()
			return
		case <-ticker.C:
			s.reap(ctx)
		}
	}
}
func (s *Service) reap(ctx context.Context) {
	now := s.Bus.Now()
	s.pool.Lock()
	active := map[Collection]bool{}
	for id, sub := range s.pool.readers {
		if !now.Before(sub.expires) {
			s.pool.remove(id)
		} else {
			active[sub.window.collection] = true
		}
	}
	s.pool.Unlock()
	for c := range active {
		err := s.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
			live, err := s.live(ctx, tx, c.Actor.Space, c.Source.ID)
			if err != nil || live != c {
				return access.ErrDenied
			}
			return s.collectible(ctx, tx, c)
		})
		if errors.Is(err, access.ErrDenied) {
			s.pool.Lock()
			for id, sub := range s.pool.readers {
				if sub.window.collection == c {
					s.pool.remove(id)
				}
			}
			s.pool.Unlock()
		}
	}
}

// Background and interactive reads use the same authority, cursor, redaction
// and in-flight request. Readers never get a separate copy of host output.
func (s *Service) pullSource(ctx context.Context, w *window, c Collection) (sampledAt int64, outcome string, err error) {
	started := s.Bus.Now()
	attempted := false
	var previous position
	var save func(context.Context, contract.Cursor, []api.LogLine) error
	if c.Source.RetentionDays > 0 {
		if s.history == nil || !c.Source.Follow {
			return 0, "", access.ErrDenied
		}
		save = func(ctx context.Context, next contract.Cursor, clean []api.LogLine) error {
			return s.archive(ctx, c, previous, next, clean)
		}
	}
	err = s.pool.pull(ctx, started, w, save, func(ctx context.Context, cur contract.Cursor) (contract.Batch, error) {
		if save != nil {
			err := s.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
				live, err := s.live(ctx, tx, c.Actor.Space, c.Source.ID)
				if err != nil || c != live || s.collectible(ctx, tx, c) != nil {
					return access.ErrDenied
				}
				previous, err = s.position(ctx, tx, c)
				return err
			})
			if err != nil {
				return contract.Batch{}, err
			}
			cur = previous.Cursor
		}
		attempted = true
		return s.Providers[c.Source.Kind].Read(ctx, c, cur, func(ctx context.Context, tx *sql.Tx) error {
			live, err := s.live(ctx, tx, c.Actor.Space, c.Source.ID)
			if err != nil || c != live {
				return access.ErrDenied
			}
			return s.collectible(ctx, tx, c)
		})
	})
	// The pulling reader owns the measurement. Waiting subscribers and
	// cached pages do not write. Recheck authority on failure as well.
	if attempted && !errors.Is(err, access.ErrDenied) && !errors.Is(err, context.Canceled) {
		sampledAt = started.UnixMilli()
		switch {
		case err == nil:
			outcome = "ok"
		case errors.Is(err, ErrOffline):
			outcome = "offline"
		default:
			outcome = "failed"
		}
	}
	return
}

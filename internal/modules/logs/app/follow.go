package app

import (
	"context"
	"database/sql"
	"sync"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type followRef struct{ space, id string }

// Keep one private reader for each opted-in source. Its token never leaves
// this process. Losing the source revision or any grant drops that reader.
func (s *Service) RunFollowers(ctx context.Context) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	active := map[followRef]string{}
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if s.history != nil {
				_ = s.expireHistory(ctx)
			}
			s.followOnce(ctx, active)
		}
	}
}
func (s *Service) followOnce(ctx context.Context, active map[followRef]string) {
	var refs []followRef
	err := s.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if err := s.Bus.Require(ctx, tx, "logs"); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT space_id,id FROM log_sources
WHERE json_extract(CAST(source AS TEXT),'$.follow')=1 AND json_extract(CAST(source AS TEXT),'$.enabled')=1
ORDER BY attempted_at,space_id,id`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var ref followRef
			if err = rows.Scan(&ref.space, &ref.id); err != nil {
				return err
			}
			refs = append(refs, ref)
		}
		return rows.Err()
	})
	if err != nil {
		return
	}
	next := make(map[followRef]string)
	var wg sync.WaitGroup
	var mu sync.Mutex
	sem := make(chan struct{}, 6)
	for _, ref := range refs {
		if ctx.Err() != nil {
			break
		}
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			if token := s.followOne(ctx, ref, active[ref]); token != "" {
				mu.Lock()
				next[ref] = token
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	for ref, token := range active {
		if token != next[ref] {
			s.pool.Lock()
			s.pool.remove(token)
			s.pool.Unlock()
		}
	}
	clear(active)
	for k, v := range next {
		active[k] = v
	}
}

func (s *Service) followOne(ctx context.Context, ref followRef, token string) string {
	var c Collection
	var sub *subscription
	if s.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		live, err := s.live(ctx, tx, ref.space, ref.id)
		if err != nil || !live.Source.Follow || (live.Source.Kind != "journal" && live.Source.Kind != "container") {
			return access.ErrDenied
		}
		c = live
		if err := s.collectible(ctx, tx, c); err != nil {
			return err
		}
		now := s.Bus.Now()
		sub = s.pool.find(now, token, c.Actor)
		if sub == nil || sub.window.collection != c {
			cursor, err := s.pool.open(now, c, c.Actor, "", api.LogRequest{})
			if err != nil {
				return err
			}
			token = cursor.Token
			sub = s.pool.find(now, token, c.Actor)
		}
		return nil
	}) != nil {
		return ""
	}
	if sub == nil {
		return ""
	}
	at, state, _ := s.pullSource(ctx, sub.window, c)
	if state == "" {
		return token
	}
	if s.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		live, err := s.live(ctx, tx, ref.space, ref.id)
		if err != nil || live != c || s.collectible(ctx, tx, c) != nil {
			return access.ErrDenied
		}
		return recordAttempt(ctx, tx, c, at, state)
	}) != nil {
		s.pool.drop(token, sub)
		return ""
	}
	return token
}

func recordAttempt(ctx context.Context, tx *sql.Tx, c Collection, at int64, state string) error {
	_, err := tx.ExecContext(ctx, `UPDATE log_sources SET attempted_at=?1,collection_state=?2,
 collected_at=CASE WHEN ?2='ok' THEN ?1 ELSE collected_at END
 WHERE space_id=?3 AND id=?4 AND revision=?5 AND attempted_at<=?1`, at, state, c.Actor.Space, c.Source.ID, c.Source.Revision)
	return err
}

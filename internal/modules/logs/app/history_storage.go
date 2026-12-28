package app

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/logs/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

const HistoryKeyPurpose = "logs-history-v1"

func (s *Service) EnableHistory(key []byte) error {
	block, err := aes.NewCipher(key)
	if err != nil {
		return err
	}
	s.history, err = cipher.NewGCMWithRandomNonce(block)
	return err
}

type position struct {
	Sequence int64
	Cursor   contract.Cursor
}

// The sequence belongs to the source revision, independent of the current
// in-memory window. Bind the sealed data to its coordinates and expiry.
func historyBinding(c Collection, kind string, seq, at, expiry int64) []byte {
	data, _ := json.Marshal([]any{kind, c.Actor.Space, c.Source.ID, c.Source.Revision, seq, at, expiry})
	return data
}
func (s *Service) position(ctx context.Context, tx *sql.Tx, c Collection) (position, error) {
	var p position
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT sequence,sealed FROM log_positions
        WHERE space_id=? AND source_id=? AND revision=?`, c.Actor.Space, c.Source.ID, c.Source.Revision).Scan(&p.Sequence, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return p, nil
	}
	if err != nil {
		return position{}, err
	}
	value, err := s.history.Open(nil, nil, raw, historyBinding(c, "position", p.Sequence, 0, 0))
	if err != nil || json.Unmarshal(value, &p.Cursor) != nil || !p.Cursor.ValidHost() {
		return position{}, access.ErrDenied
	}
	return p, nil
}

// An idle reader can be replaced while its last network call is pending.
// Compare the sealed checkpoint again before appending the scrubbed batch.
func (s *Service) archive(ctx context.Context, c Collection, previous position, next contract.Cursor, clean []api.LogLine) error {
	if !next.ValidHost() {
		return access.ErrInvalid
	}
	if len(clean) == 0 && previous.Cursor == next {
		return nil
	}
	return s.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		live, err := s.live(ctx, tx, c.Actor.Space, c.Source.ID)
		if err != nil || live != c || s.collectible(ctx, tx, c) != nil {
			return access.ErrDenied
		}
		p, err := s.position(ctx, tx, c)
		if err != nil {
			return err
		}
		if p != previous {
			return access.ErrConflict
		}
		expires := s.Bus.Now().Add(time.Duration(c.Source.RetentionDays) * 24 * time.Hour).UnixMilli()
		for _, v := range clean {
			p.Sequence++
			v.Sequence = p.Sequence
			data, err := json.Marshal(v)
			if err != nil {
				return err
			}
			sealed := s.history.Seal(nil, nil, data, historyBinding(c, "line", v.Sequence, v.At, expires))
			if _, err = tx.ExecContext(ctx, `INSERT INTO log_history(space_id,source_id,revision,sequence,event_at,expires_at,sealed) VALUES(?,?,?,?,?,?,?)`, c.Actor.Space, c.Source.ID, c.Source.Revision, v.Sequence, v.At, expires, sealed); err != nil {
				return err
			}
		}
		data, err := json.Marshal(next)
		if err != nil {
			return err
		}
		sealed := s.history.Seal(nil, nil, data, historyBinding(c, "position", p.Sequence, 0, 0))
		_, err = tx.ExecContext(ctx, `INSERT INTO log_positions(space_id,source_id,revision,sequence,sealed) VALUES(?,?,?,?,?)
          ON CONFLICT(space_id,source_id) DO UPDATE SET revision=excluded.revision,sequence=excluded.sequence,sealed=excluded.sealed`, c.Actor.Space, c.Source.ID, c.Source.Revision, p.Sequence, sealed)
		return err
	})
}

func resetHistory(ctx context.Context, tx *sql.Tx, space, id string) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM log_positions WHERE space_id=? AND source_id=?", space, id); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "DELETE FROM log_history WHERE space_id=? AND source_id=?", space, id)
	return err
}

// History queries also enforce expiry. Use small transactions to avoid
// monopolizing the serialized writer when a busy instance comes back online.
func (s *Service) expireHistory(ctx context.Context) error {
	return s.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if err := s.Bus.Require(ctx, tx, "logs"); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM log_history WHERE rowid IN
          (SELECT rowid FROM log_history WHERE expires_at<=? ORDER BY expires_at LIMIT 4096)`, s.Bus.Now().UnixMilli())
		return err
	})
}

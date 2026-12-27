package app

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/Yui100901/matrestra/api"
)

func (s *Service) limited(ctx context.Context, q queryer, key []byte) error {
	var failures int
	err := q.QueryRowContext(ctx, "SELECT failures FROM sign_in_limits WHERE key_hash=? AND retry_at>?", key, s.bus.Now().UnixMilli()).Scan(&failures)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if failures >= 5 {
		return ErrLimit
	}
	return nil
}

// Login verifies the password outside SQLite, then rechecks both revision
// counters before issuing a session. A failed lookup still runs Argon2id.
func (s *Service) Login(ctx context.Context, in api.Login) (string, error) {
	if !handle.MatchString(in.Space) || !handle.MatchString(in.Handle) || len(in.Password) > 256 {
		return "", ErrSession
	}
	key := sha256.Sum256([]byte(strings.ToLower(in.Space + "/" + in.Handle)))
	if err := s.limited(ctx, s.bus.DB.Read(), key[:]); err != nil {
		return "", err
	}
	var a identity
	var salt, want []byte
	var temporaryUntil int64
	var used bool
	err := s.bus.DB.Read().QueryRowContext(ctx, `SELECT z.id,m.id,m.revision,p.id,p.epoch,p.password_salt,p.password_hash,p.temporary_until,p.temporary_used
   FROM spaces z JOIN memberships m ON z.id=m.space_id JOIN principals p ON p.id=m.principal_id
   WHERE z.slug=? AND m.handle=? AND m.enabled=1 AND p.enabled=1 AND p.kind='person'`, in.Space, in.Handle).Scan(
		&a.space.ID, &a.member.ID, &a.member.Revision, &a.principal, &a.epoch, &salt, &want, &temporaryUntil, &used)
	if errors.Is(err, sql.ErrNoRows) {
		salt = make([]byte, 16)
		want = make([]byte, 32)
	} else if err != nil {
		return "", err
	}
	got, err := s.hash(ctx, in.Password, salt)
	if err != nil {
		return "", err
	}
	match := subtle.ConstantTimeCompare(got, want) == 1 && a.member.ID != ""
	var token string
	err = s.bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if err := s.limited(ctx, tx, key[:]); err != nil {
			return err
		}
		now := s.bus.Now()
		if _, err := tx.ExecContext(ctx, "DELETE FROM sign_in_limits WHERE retry_at<=?", now.UnixMilli()); err != nil {
			return err
		}
		if temporaryUntil != 0 && (used || temporaryUntil <= now.UnixMilli()) {
			match = false
		}
		if !match {
			_, err := tx.ExecContext(ctx, `INSERT INTO sign_in_limits VALUES(?,1,?)
    ON CONFLICT(key_hash) DO UPDATE SET failures=failures+1`, key[:], now.Add(time.Minute).UnixMilli())
			if err != nil {
				return err
			}
			return s.bus.Audit(ctx, tx, a.trace("iam"), "account.login", "denied")
		}
		var one int
		err := tx.QueryRowContext(ctx, `SELECT 1 FROM principals p JOIN memberships m ON m.principal_id=p.id
   WHERE m.id=? AND m.enabled=1 AND m.revision=? AND p.enabled=1 AND p.epoch=?`, a.member.ID, a.member.Revision, a.epoch).Scan(&one)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrSession
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM sign_in_limits WHERE key_hash=?", key[:]); err != nil {
			return err
		}
		expires := now.Add(SessionLifetime).UnixMilli()
		if temporaryUntil != 0 {
			// Concurrent successful password comparisons race only here.
			// Consumption and session issuance commit together.
			res, err := tx.ExecContext(ctx, `UPDATE principals SET temporary_used=1
 WHERE id=? AND epoch=? AND must_change=1 AND temporary_used=0 AND temporary_until>?`, a.principal, a.epoch, now.UnixMilli())
			if err != nil {
				return err
			}
			if n, err := res.RowsAffected(); err != nil || n != 1 {
				return ErrSession
			}
			expires = min(expires, temporaryUntil)
		}
		token, err = s.issue(ctx, tx, a.member.ID, a.epoch, expires)
		if err != nil {
			return err
		}
		return s.bus.Audit(ctx, tx, a.trace(a.member.ID), "account.login", "ok")
	})
	if err != nil {
		return "", err
	}
	if !match {
		return "", ErrSession
	}
	return token, nil
}

func (s *Service) ChangePassword(ctx context.Context, in api.PasswordChange) error {
	if in.Current == in.Next {
		return ErrInvalid
	}
	if err := s.Verify(ctx, in.Current); err != nil {
		return err
	}
	salt, hash, err := s.password(ctx, in.Next)
	if err != nil {
		return err
	}
	const action = "account.password"
	return s.run(ctx, action, "", func(ctx context.Context, tx *sql.Tx, a identity) error {
		_, err := tx.ExecContext(ctx, `UPDATE principals SET password_salt=?,password_hash=?,epoch=epoch+1,must_change=0,temporary_until=0,temporary_used=0 WHERE id=?`, salt, hash, a.principal)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE member_id IN (SELECT id FROM memberships WHERE principal_id=?)", a.principal); err != nil {
			return err
		}
		// Clearing a mandatory change makes the member eligible for a live
		// permission preview. An ordinary rotation has no directory effect.
		if a.mustChange {
			if err := bump(ctx, tx, a.space.ID); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, "UPDATE iam_setup SET root_prompt=0 WHERE root_principal=?", a.principal); err != nil {
			return err
		}
		return s.bus.Audit(ctx, tx, a.trace(a.member.ID), action, "ok")
	})
}

// SkipPasswordPrompt dismisses only the installation recommendation. The
// mandatory temporary-password check in run still applies to every request.
func (s *Service) SkipPasswordPrompt(ctx context.Context) error {
	const action = "account.password_skip"
	return s.run(ctx, action, "", func(ctx context.Context, tx *sql.Tx, a identity) error {
		if !a.member.InstallationRoot {
			return ErrDenied
		}
		if _, err := tx.ExecContext(ctx, "UPDATE iam_setup SET root_prompt=0 WHERE root_principal=?", a.principal); err != nil {
			return err
		}
		return s.bus.Audit(ctx, tx, a.trace(a.member.ID), action, "ok")
	})
}

// ExpireRestored removes all previously issued credentials before a restored
// instance can be resumed. Principals remain, active sessions never return.
func ExpireRestored(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM sessions"); err != nil {
		return err
	}
	// A backup may predate the only permitted use of a temporary password.
	if _, err := tx.ExecContext(ctx, "UPDATE principals SET temporary_used=1 WHERE temporary_until>0"); err != nil {
		return err
	}
	// A recent snapshot can predate the consumption of the current code.
	if _, err := tx.ExecContext(ctx, "UPDATE iam_authenticators SET last_step=max(last_step,?)", time.Now().Unix()/30); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "UPDATE iam_setup SET token_hash=NULL,valid_until=0,code_mode=1 WHERE singleton=1 AND completed_at IS NULL")
	return err
}

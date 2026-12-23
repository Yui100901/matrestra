package app

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base32"
	"errors"
	"time"

	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"

	"github.com/Yui100901/matrestra/api"
)

const AuthenticatorKey = "iam/totp/aes-256-gcm"

// ConfigureAuthenticator is called once by the composition root before any
// listener starts. A configured factor never falls back to password-only.
func (s *Service) ConfigureAuthenticator(key []byte) error {
	if len(key) != 32 || s.authenticator != nil {
		return ErrInvalid
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return err
	}
	s.authenticator, err = cipher.NewGCMWithRandomNonce(block)
	return err
}

func enabledFactor(ctx context.Context, tx *sql.Tx, principal string) (bool, error) {
	var n int
	err := tx.QueryRowContext(ctx, "SELECT count(*) FROM iam_authenticators WHERE principal_id=?", principal).Scan(&n)
	return n == 1, err
}

func (s *Service) Authenticator(ctx context.Context) (api.Authenticator, error) {
	var out api.Authenticator
	err := s.run(ctx, "authenticator.read", "", func(ctx context.Context, tx *sql.Tx, a identity) error {
		var err error
		out.Enabled, err = enabledFactor(ctx, tx, a.principal)
		return err
	})
	return out, err
}

func factorContext(a identity, pending bool) []byte {
	id := AuthenticatorKey + "/" + a.principal
	if pending {
		id += "/pending/" + a.session
	}
	return []byte(id)
}

func (s *Service) BeginAuthenticator(ctx context.Context, in api.Proof) (api.Enrollment, error) {
	var out api.Enrollment
	if s.authenticator == nil || in.Code != "" {
		return out, ErrInvalid
	}
	if err := s.Verify(ctx, in.Password); err != nil {
		return out, err
	}
	err := s.run(ctx, "authenticator.begin", "", func(ctx context.Context, tx *sql.Tx, a identity) error {
		enabled, err := enabledFactor(ctx, tx, a.principal)
		if err != nil {
			return err
		}
		if enabled {
			return ErrConflict
		}
		seed := make([]byte, 20)
		rand.Read(seed)
		defer clear(seed)
		cipher := s.authenticator.Seal(nil, nil, seed, factorContext(a, true))
		now := s.bus.Now()
		out = api.Enrollment{Secret: base32.StdEncoding.EncodeToString(seed), ExpiresAt: min(a.expiry, now.Add(5*time.Minute).UnixMilli())}
		if _, err := tx.ExecContext(ctx, "DELETE FROM iam_pending_authenticators WHERE expires_at<=? OR session_id=?", now.UnixMilli(), a.session); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO iam_pending_authenticators VALUES(?,?,?)", a.session, cipher, out.ExpiresAt); err != nil {
			return err
		}
		return s.bus.Audit(ctx, tx, a.trace(a.member.ID), "authenticator.begin", "ok")
	})
	if err != nil {
		return api.Enrollment{}, err
	}
	return out, nil
}

// Accept a single six-digit RFC 6238 code for the current or immediately
// preceding 30-second window. The library never accepts a future step here.
func matchingStep(seed []byte, code string, now time.Time, last int64) (int64, error) {
	if len(code) != 6 {
		return 0, nil
	}
	key := base32.StdEncoding.EncodeToString(seed)
	opts := totp.ValidateOpts{Period: 30, Skew: 0, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1}
	for _, stamp := range []time.Time{now, now.Add(-30 * time.Second)} {
		step := stamp.Unix() / 30
		if step <= last {
			continue
		}
		ok, err := totp.ValidateCustom(code, key, stamp, opts)
		if err != nil {
			return 0, err
		}
		if ok {
			return step, nil
		}
	}
	return 0, nil
}

// A mismatch commits only its rate limit and denial audit. The caller must
// return without authorizing or mutating business state when ok is false.
func (s *Service) claimFactor(ctx context.Context, tx *sql.Tx, a identity, code string, enroll bool) (bool, error) {
	var sealed []byte
	var last int64
	var err error
	now := s.bus.Now()
	if enroll {
		err = tx.QueryRowContext(ctx, "SELECT ciphertext FROM iam_pending_authenticators WHERE session_id=? AND expires_at>?", a.session, now.UnixMilli()).Scan(&sealed)
	} else {
		err = tx.QueryRowContext(ctx, "SELECT ciphertext,last_step FROM iam_authenticators WHERE principal_id=?", a.principal).Scan(&sealed, &last)
	}
	if errors.Is(err, sql.ErrNoRows) {
		if !enroll && code == "" {
			return true, nil
		}
		return false, ErrDenied
	}
	if err != nil {
		return false, err
	}
	if s.authenticator == nil {
		return false, ErrDenied
	}
	key := sha256.Sum256([]byte("totp\x00" + a.principal))
	if err := s.limited(ctx, tx, key[:]); err != nil {
		return false, err
	}
	seed, err := s.authenticator.Open(nil, nil, sealed, factorContext(a, enroll))
	if err != nil {
		return false, ErrDenied
	}
	defer clear(seed)
	step, err := matchingStep(seed, code, now, last)
	if err != nil {
		return false, err
	}
	if step == 0 {
		if _, err := tx.ExecContext(ctx, "DELETE FROM sign_in_limits WHERE retry_at<=?", now.UnixMilli()); err != nil {
			return false, err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO sign_in_limits VALUES(?,1,?)
   ON CONFLICT(key_hash) DO UPDATE SET failures=failures+1`, key[:], now.Add(time.Minute).UnixMilli()); err != nil {
			return false, err
		}
		return false, s.bus.Audit(ctx, tx, a.trace(a.member.ID), "authenticator.verify", "denied")
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM sign_in_limits WHERE key_hash=?", key[:]); err != nil {
		return false, err
	}
	if enroll {
		encoded := s.authenticator.Seal(nil, nil, seed, factorContext(a, false))
		_, err = tx.ExecContext(ctx, "INSERT INTO iam_authenticators VALUES(?,?,?)", a.principal, encoded, step)
	} else {
		_, err = tx.ExecContext(ctx, "UPDATE iam_authenticators SET last_step=? WHERE principal_id=?", step, a.principal)
	}
	return err == nil, err
}

func (s *Service) CancelAuthenticator(ctx context.Context, in api.Done) error {
	if !in.OK {
		return ErrInvalid
	}
	return s.run(ctx, "authenticator.cancel", "", func(ctx context.Context, tx *sql.Tx, a identity) error {
		_, err := tx.ExecContext(ctx, "DELETE FROM iam_pending_authenticators WHERE session_id=?", a.session)
		return err
	})
}

func (s *Service) EnableAuthenticator(ctx context.Context, in api.ActivateAuthenticator) error {
	return s.setFactor(ctx, in.Code, true)
}

func (s *Service) DisableAuthenticator(ctx context.Context, in api.Proof) error {
	if err := s.Verify(ctx, in.Password); err != nil {
		return err
	}
	return s.setFactor(ctx, in.Code, false)
}

func (s *Service) setFactor(ctx context.Context, code string, enable bool) error {
	action := "authenticator.disable"
	if enable {
		action = "authenticator.enable"
	}
	var ok bool
	err := s.run(ctx, action, "", func(ctx context.Context, tx *sql.Tx, a identity) error {
		active, err := enabledFactor(ctx, tx, a.principal)
		if err != nil {
			return err
		}
		if active == enable {
			return ErrConflict
		}
		ok, err = s.claimFactor(ctx, tx, a, code, enable)
		if err != nil || !ok {
			return err
		}
		if !enable {
			if _, err := tx.ExecContext(ctx, "DELETE FROM iam_authenticators WHERE principal_id=?", a.principal); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM iam_pending_authenticators WHERE session_id IN
   (SELECT t.id FROM sessions t JOIN memberships m ON m.id=t.member_id WHERE m.principal_id=?)`, a.principal); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM iam_confirmations WHERE session_id IN
   (SELECT t.id FROM sessions t JOIN memberships m ON m.id=t.member_id WHERE m.principal_id=?)`, a.principal); err != nil {
			return err
		}
		return s.bus.Audit(ctx, tx, a.trace(a.member.ID), action, "ok")
	})
	if err == nil && !ok {
		return ErrDenied
	}
	return err
}

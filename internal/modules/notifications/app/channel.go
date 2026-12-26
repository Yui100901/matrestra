// Package app owns per-space mail configuration, verified recipients and
// delivery receipts. All network I/O happens outside database transactions.
package app

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/notifications/transport"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

const (
	KeyPurpose = "notifications/mail/v1"
	moduleID   = "notifications"
	manage     = "notifications.manage"
	receive    = "notifications.receive"
	configure  = "notifications.configure"
)

type Vault interface {
	Resolve(context.Context, *sql.Tx, access.Subject, string, api.VaultUse) (api.VaultUse, error)
	WithConsumer(context.Context, access.Subject, string, api.VaultUse, func(context.Context, *sql.Tx) error, func([]byte) error) error
}

// Source returns evidence for the exact currently authorized subscription or
// service. It is called both when enqueuing and immediately before delivery.
type Source func(context.Context, *sql.Tx, access.Subject, string, string) (string, error)

type Service struct {
	access.Runtime
	Vault              Vault
	Sender             transport.Sender
	Device, Monitoring Source
	box                cipher.AEAD
	codeKey            []byte
}

func New(rt access.Runtime, vault Vault, key []byte) (*Service, error) {
	if len(key) != 32 || vault == nil {
		return nil, access.ErrInvalid
	}
	c, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	box, err := cipher.NewGCMWithRandomNonce(c)
	if err != nil {
		return nil, err
	}
	k, err := hkdf.Key(sha256.New, key, nil, "mail-verification", 32)
	if err != nil {
		return nil, err
	}
	return &Service{Runtime: rt, Vault: vault, Sender: transport.SMTP{}, box: box, codeKey: k}, nil
}

type channel struct {
	Settings         api.SMTP
	Owner            access.Subject
	Reference, Stamp string
}

func readChannel(ctx context.Context, tx *sql.Tx, space string) (channel, error) {
	var c channel
	var raw, actor []byte
	var revision int64
	var enabled bool
	err := tx.QueryRowContext(ctx, `SELECT revision,enabled,settings,owner,reference_id,stamp FROM notification_smtp WHERE space_id=?`, space).
		Scan(&revision, &enabled, &raw, &actor, &c.Reference, &c.Stamp)
	if errors.Is(err, sql.ErrNoRows) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if err = json.Unmarshal(raw, &c.Settings); err != nil {
		return c, err
	}
	c.Settings.Enabled, c.Settings.Revision = enabled, revision
	err = json.Unmarshal(actor, &c.Owner)
	return c, err
}

func (c channel) use() api.VaultUse {
	return api.VaultUse{Purpose: "integration", Kind: "connection", Target: transport.Target(c.Settings), Version: c.Settings.Version, ReferenceID: c.Reference}
}

func (s *Service) inspect(ctx context.Context, tx *sql.Tx, a access.Subject, v api.SMTP) (channel, error) {
	old, err := readChannel(ctx, tx, a.Space)
	if err != nil {
		return channel{}, err
	}
	if v.Revision != old.Settings.Revision {
		return channel{}, access.ErrConflict
	}
	c := channel{Settings: v, Owner: a}
	if !v.Enabled {
		// Revoking the old owner or reference must never prevent shutdown.
		if !old.Settings.Enabled {
			return channel{}, access.ErrConflict
		}
		c.Settings = old.Settings
		c.Settings.Enabled = false
		return c, nil
	}
	if !transport.Valid(v) || v.Version <= 0 || v.CredentialID == "" {
		return channel{}, access.ErrInvalid
	}
	ref, err := s.Vault.Resolve(ctx, tx, a, v.CredentialID, c.use())
	if err != nil {
		return channel{}, err
	}
	c.Reference = ref.ReferenceID
	c.Stamp, err = s.GrantStamp(ctx, tx, a, access.ObjectCheck{Point: manage}, access.ObjectCheck{Point: "vault.use"})
	return c, err
}

// liveChannel verifies the original operator, grants, vault target and exact
// credential version. An equivalent re-grant cannot revive prior authority.
func (s *Service) liveChannel(ctx context.Context, tx *sql.Tx, space string) (channel, error) {
	c, err := readChannel(ctx, tx, space)
	if err != nil {
		return channel{}, err
	}
	if !c.Settings.Enabled || c.Owner.Space != space || c.Reference == "" {
		return channel{}, access.ErrDenied
	}
	fresh, err := s.inspect(ctx, tx, c.Owner, c.Settings)
	if err != nil {
		return channel{}, err
	}
	if fresh != c {
		return channel{}, access.ErrDenied
	}
	return c, nil
}

func (s *Service) Settings(ctx context.Context) (api.SMTP, error) {
	var out api.SMTP
	err := s.Run(ctx, "notifications.settings", manage, func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		c, err := readChannel(ctx, tx, a.Space)
		out = c.Settings
		return err
	})
	if err != nil {
		return api.SMTP{}, err
	}
	return out, nil
}
func (s *Service) Review(ctx context.Context, in api.SMTPReview) (api.Ticket, error) {
	return s.Confirm(ctx, in.Proof, configure, manage, func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		return s.inspect(ctx, tx, a, in.Settings)
	})
}
func (s *Service) Apply(ctx context.Context, in api.SMTPApply) (api.SMTP, error) {
	var out api.SMTP
	err := s.Run(ctx, configure, manage, func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		c, err := s.inspect(ctx, tx, a, in.Settings)
		if err != nil {
			return err
		}
		if err = s.Consume(ctx, tx, in.Token, configure, c); err != nil {
			return err
		}
		c.Settings.Revision++
		raw, err := json.Marshal(c.Settings)
		if err != nil {
			return err
		}
		owner, err := json.Marshal(a)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO notification_smtp VALUES(?,?,?,?,?,?,?)
 ON CONFLICT(space_id) DO UPDATE SET revision=excluded.revision,enabled=excluded.enabled,settings=excluded.settings,
 owner=excluded.owner,reference_id=excluded.reference_id,stamp=excluded.stamp`, a.Space, c.Settings.Revision, c.Settings.Enabled, raw, owner, c.Reference, c.Stamp)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE notification_mail SET state='cancelled',reason='channel',next_at=0,updated_at=?
 WHERE space_id=? AND state='queued'`, s.Bus.Now().UnixMilli(), a.Space); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE notification_email SET pending=NULL,nonce='',expires_at=0 WHERE space_id=?`, a.Space); err != nil {
			return err
		}
		out = c.Settings
		return s.Audit(ctx, tx, a, configure, "smtp."+strconv.FormatInt(out.Revision, 10))
	})
	if err != nil {
		return api.SMTP{}, err
	}
	return out, nil
}

// Suspend is used on module disable and backup recovery. Configuration is
// retained for inspection, but requires a new explicit review before use.
func Suspend(ctx context.Context, tx *sql.Tx) error {
	if err := work.RemoveSchedule(ctx, tx, moduleID, timerID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE notification_smtp SET enabled=0,revision=revision+1 WHERE enabled=1`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE notification_email SET pending=NULL,nonce='',expires_at=0,devices=0,services=0,revision=revision+1`); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE notification_mail SET state=CASE WHEN state='sending' THEN 'unknown' ELSE 'cancelled' END,reason='suspended',next_at=0 WHERE state IN ('queued','sending')`)
	return err
}

func unavailable(err error) bool {
	return errors.Is(err, access.ErrDenied) || errors.Is(err, access.ErrConflict) || errors.Is(err, work.ErrUnavailable)
}

package app

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"

	"github.com/Yui100901/matrestra/api"
	identity "github.com/Yui100901/matrestra/internal/modules/identity/contract"
	"github.com/Yui100901/matrestra/internal/modules/licenses/contract"
	"github.com/Yui100901/matrestra/internal/modules/licenses/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Activate runs inside the authenticated device effect transaction. The
// signed request receipt, activation and binding all share its outcome.
func (s *Service) Activate(ctx context.Context, tx *sql.Tx, d identity.Subject, c contract.Activation) (contract.Activated, error) {
	var denied contract.Activated
	if !requestID.MatchString(c.RequestID) || c.InstallationID == "" || c.ReleaseID == "" || len(c.Key) != len(keyPrefix)+43 ||
		!strings.HasPrefix(c.Key, keyPrefix) {
		return denied, access.ErrInvalid
	}
	seed, err := base64.RawURLEncoding.Strict().DecodeString(c.Key[len(keyPrefix):])
	clear(seed)
	if err != nil || len(seed) != 32 {
		return denied, access.ErrInvalid
	}
	if err := s.Bus.Require(ctx, tx, "licenses"); err != nil {
		return denied, err
	}
	x, err := s.ResolveSoftware(ctx, tx, d, c.InstallationID, c.ReleaseID, false)
	if err != nil {
		return denied, err
	}
	digest := s.digest(c.Key)
	request := sha256.Sum256([]byte(c.RequestID))
	material, err := json.Marshal([]any{"activate-v1", c.InstallationID, c.ReleaseID, digest})
	if err != nil {
		return denied, err
	}
	command := sha256.Sum256(material)
	var prior []byte
	var observed string
	var generation int64
	err = tx.QueryRowContext(ctx, `SELECT command_hash,binding_id,binding_generation FROM license_activations
 WHERE space_id=? AND device_id=? AND request_hash=?`, d.Space, d.DeviceID, request[:]).Scan(&prior, &observed, &generation)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return denied, err
	}
	if err == nil && subtle.ConstantTimeCompare(prior, command[:]) != 1 {
		return denied, access.ErrConflict
	}
	now := s.Bus.Now().UnixMilli()
	v, err := read(tx.QueryRowContext(ctx, `SELECT id,product_id,revision,generation,status,key_version,hint,issued_at,changed_at,activated_at,
 expires_at,archived_at,duration_seconds,duration_months,month_anchor_day,binding_limit,seat_limit,entitlements
 FROM license_registry
 WHERE space_id=? AND product_id=? AND key_version=? AND digest=?`, d.Space, x.Product.ID, keyVersion, digest), now)
	if err != nil {
		return denied, err
	}
	months := v.Terms.DurationMonths
	v, ok := domain.Activate(v, now)
	if !ok || v.ChangedAt > now {
		return denied, access.ErrDenied
	}
	b, err := primary(ctx, tx, d.Space, c.InstallationID)
	if err != nil {
		return denied, err
	}
	if observed != "" && (observed != b.ID || generation != b.Generation || b.ReactivationRequired) {
		return denied, access.ErrDenied
	}
	if b.ID != "" && b.Device != d.DeviceID {
		return denied, access.ErrDenied
	}
	if b.License != v.ID {
		if observed != "" {
			return denied, access.ErrDenied
		}
		b, err = s.start(ctx, tx, d, x.Installation, v, b, now, months)
		if err != nil {
			return denied, err
		}
	} else if b.ReactivationRequired {
		if b.BoundAt > now {
			return denied, access.ErrDenied
		}
		result, err := tx.ExecContext(ctx, `UPDATE license_bindings SET reactivation_required=0
 WHERE space_id=? AND id=? AND generation=? AND ended_at=0 AND reactivation_required=1`, d.Space, b.ID, b.Generation)
		if err != nil {
			return denied, err
		}
		if n, err := result.RowsAffected(); err != nil || n != 1 {
			return denied, access.ErrConflict
		}
		a := access.Subject{Space: d.Space, Member: d.DeviceID, Principal: "device." + d.DeviceID}
		v.Revision++
		v.ChangedAt = now
		if err := s.update(ctx, tx, a, "licenses.reactivate", v, 0); err != nil {
			return denied, err
		}
	}
	if observed == "" {
		_, err := tx.ExecContext(ctx, `INSERT INTO license_activations(space_id,device_id,request_hash,command_hash,binding_id,at,binding_generation)
 VALUES(?,?,?,?,?,?,?)`, d.Space, d.DeviceID, request[:], command[:], b.ID, now, b.Generation)
		if err != nil {
			return denied, err
		}
	}
	return contract.Activated{BindingID: b.ID, Generation: b.Generation, ExpiresAt: v.ExpiresAt}, nil
}

func (s *Service) start(ctx context.Context, tx *sql.Tx, d identity.Subject, i api.Installation, v api.License, old binding, now, months int64) (binding, error) {
	var count int
	var blocked bool
	if err := tx.QueryRowContext(ctx, `SELECT
 (SELECT count(*) FROM license_bindings WHERE space_id=? AND license_id=? AND ended_at=0),
 EXISTS(SELECT 1 FROM license_bindings WHERE space_id=? AND license_id=? AND installation_id=? AND reason IN ('transfer','unbind'))`,
		d.Space, v.ID, d.Space, v.ID, i.ID).Scan(&count, &blocked); err != nil {
		return binding{}, err
	}
	// An old machine knowing the license key cannot undo an operator's move.
	// Only a later explicit transfer can assign that pair again.
	if blocked {
		return binding{}, access.ErrDenied
	}
	if v.Terms.BindingLimit > 0 && count >= v.Terms.BindingLimit {
		return binding{}, contract.ErrQuota
	}
	a := access.Subject{Space: d.Space, Member: d.DeviceID, Principal: "device." + d.DeviceID}
	if old.ID != "" {
		previous, err := load(ctx, tx, d.Space, api.LicenseRef{ID: old.License, ProductID: i.ProductID}, now)
		if err != nil {
			return binding{}, err
		}
		if previous.State != "expired" || previous.ChangedAt > now {
			return binding{}, access.ErrConflict
		}
		if err := end(ctx, tx, d.Space, old.ID, "replace", now); err != nil {
			return binding{}, err
		}
		if err := s.recall(ctx, tx, contract.Recall{Space: d.Space, LicenseID: previous.ID, BindingID: old.ID, Reason: "replace", At: now}); err != nil {
			return binding{}, err
		}
		previous.Revision++
		previous.ChangedAt = now
		if err := s.update(ctx, tx, a, "licenses.replace", previous, 0); err != nil {
			return binding{}, err
		}
	}
	b, err := bind(ctx, tx, d.Space, v, i, now)
	if err != nil {
		return binding{}, err
	}
	v.Revision++
	v.ChangedAt = now
	if err := s.update(ctx, tx, a, "licenses.activate", v, months); err != nil {
		return binding{}, err
	}
	return b, nil
}

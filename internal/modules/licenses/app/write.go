package app

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/licenses/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

const keyVersion = 1
const keyPrefix = "mlic1_"

func (s *Service) digest(value string) []byte {
	mac := hmac.New(sha256.New, s.key[:])
	mac.Write([]byte(value))
	return mac.Sum(nil)
}

func (s *Service) issue(ctx context.Context, tx *sql.Tx, a access.Subject, o operation) (api.LicenseResult, error) {
	var result api.LicenseResult
	terms := o.terms
	entitlements, err := json.Marshal(terms.Entitlements)
	if err != nil {
		return result, err
	}
	result.Revision = 1
	for range o.Change.Count {
		var seed [32]byte
		if _, err := rand.Read(seed[:]); err != nil {
			return api.LicenseResult{}, err
		}
		value := keyPrefix + base64.RawURLEncoding.EncodeToString(seed[:])
		clear(seed[:])
		v := api.License{ID: rand.Text(), ProductID: o.Change.ProductID, Revision: 1, Generation: 1, KeyVersion: keyVersion,
			Hint: value[len(value)-6:], IssuedAt: o.now, ChangedAt: o.now, Terms: terms, State: "inactive"}
		// A transferred term starts immediately. Binding the installation
		// later must not extend the old deadline, even for the first binding.
		if o.Change.Cutover != nil {
			v.ActivatedAt, v.ExpiresAt, v.State = o.now, o.now+terms.DurationSeconds*1000, "active"
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO license_registry
 (space_id,id,product_id,revision,generation,status,key_version,digest,hint,issued_at,changed_at,duration_seconds,duration_months,binding_limit,seat_limit,entitlements,activated_at,expires_at)
 VALUES(?,?,?,1,1,'open',?,?,?,?,?,?,?,?,?,?,?,?)`, a.Space, v.ID, v.ProductID, keyVersion, s.digest(value), v.Hint, o.now, o.now,
			terms.DurationSeconds, terms.DurationMonths, terms.BindingLimit, terms.SeatLimit, entitlements, v.ActivatedAt, v.ExpiresAt)
		if err != nil {
			return api.LicenseResult{}, err
		}
		if old := o.Change.Cutover; old != nil {
			_, err = tx.ExecContext(ctx, `INSERT INTO license_cutovers(space_id,reference,license_id,stopped_at,offline_until,expires_at)
 VALUES(?,?,?,?,?,?)`, a.Space, old.Reference, v.ID, old.StoppedAt, old.OfflineUntil, old.ExpiresAt)
			if err != nil {
				return api.LicenseResult{}, err
			}
		}
		if err := s.event(ctx, tx, a, "licenses.issue", v, terms.DurationMonths); err != nil {
			return api.LicenseResult{}, err
		}
		result.IDs = append(result.IDs, v.ID)
		result.Keys = append(result.Keys, api.IssuedKey{ID: v.ID, Key: value})
	}
	return result, nil
}

func (s *Service) event(ctx context.Context, tx *sql.Tx, a access.Subject, op string, v api.License, months int64) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO license_events(space_id,license_id,revision,action,subject,at,expires_at,duration_seconds,duration_months)
 VALUES(?,?,?,?,?,?,?,?,?)`, a.Space, v.ID, v.Revision, op, a.Member, v.ChangedAt, v.ExpiresAt, v.Terms.DurationSeconds, months)
	if err != nil {
		return err
	}
	return s.Audit(ctx, tx, a, op, v.ID)
}

func (s *Service) update(ctx context.Context, tx *sql.Tx, a access.Subject, op string, v api.License, months int64) error {
	entitlements, err := json.Marshal(v.Terms.Entitlements)
	if err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `UPDATE license_registry SET revision=?,generation=?,status=?,hint=?,
 digest=CASE WHEN ? THEN NULL ELSE digest END,changed_at=?,activated_at=?,expires_at=?,archived_at=?,
 duration_seconds=?,duration_months=?,month_anchor_day=?,binding_limit=?,seat_limit=?,entitlements=?
 WHERE space_id=? AND product_id=? AND id=? AND revision=?`, v.Revision, v.Generation, domain.Stored(v), v.Hint, v.State == "cleaned",
		v.ChangedAt, v.ActivatedAt, v.ExpiresAt, v.ArchivedAt, v.Terms.DurationSeconds, v.Terms.DurationMonths, v.MonthAnchorDay,
		v.Terms.BindingLimit, v.Terms.SeatLimit, entitlements,
		a.Space, v.ProductID, v.ID, v.Revision-1)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return access.ErrConflict
	}
	return s.event(ctx, tx, a, op, v, months)
}

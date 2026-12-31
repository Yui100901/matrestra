package app

import (
	"context"
	"database/sql"
	"time"

	identity "github.com/Yui100901/matrestra/internal/modules/identity/contract"
	"github.com/Yui100901/matrestra/internal/modules/licenses/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Reconciliation and disabling commercial admission both discard ephemeral
// seats. A normal restart does neither.
func ClearSeats(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM license_leases")
	return err
}

// BeforeResume runs only when leaving historical snapshot isolation. A newly
// enrolled device could otherwise activate a key revoked after the backup.
// Use the existing reversible revocation gate and record the distinct cause.
// Preserve the original deadline, terms, key digest and idempotency receipts.
func BeforeResume(ctx context.Context, tx *sql.Tx) error {
	if err := ClearSeats(ctx, tx); err != nil {
		return err
	}
	now := time.Now().UnixMilli()
	// Use the same cutoff in all three statements. Expired, banned, archived
	// and already revoked keys retain their original status and history.
	const recordHold = `INSERT INTO license_events
 (space_id,license_id,revision,action,subject,at,expires_at,duration_seconds)
 SELECT space_id,id,revision+1,'licenses.recovery_hold','local',max(?,changed_at),expires_at,duration_seconds
 FROM license_registry WHERE status='open' AND archived_at=0 AND (activated_at=0 OR expires_at>?)`
	const endBindings = `UPDATE license_bindings AS b SET ended_at=max(?,bound_at),reason='recovery_hold'
 WHERE ended_at=0 AND EXISTS (SELECT 1 FROM license_registry r
 WHERE r.space_id=b.space_id AND r.id=b.license_id
 AND r.status='open' AND r.archived_at=0 AND (r.activated_at=0 OR r.expires_at>?))`
	const hold = `UPDATE license_registry SET status='revoked',generation=generation+1,
 revision=revision+1,changed_at=max(?,changed_at)
 WHERE status='open' AND archived_at=0 AND (activated_at=0 OR expires_at>?)`
	if _, err := tx.ExecContext(ctx, recordHold, now, now); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, endBindings, now, now); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, hold, now, now)
	return err
}

func DropDevice(ctx context.Context, tx *sql.Tx, drop identity.Invalidation) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM license_leases WHERE space_id=? AND device_id=? AND session_generation<=?`,
		drop.Space, drop.DeviceID, drop.Generation)
	return err
}

func DropInstallations(ctx context.Context, tx *sql.Tx, space string, ids []string) error {
	const drop = "DELETE FROM license_leases WHERE space_id=? AND installation_id=?"
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx, drop, space, id); err != nil {
			return err
		}
	}
	return nil
}

type occupied struct {
	binding, installation     string
	session, version          int64
	since, last, until, grace int64
}

// Match the capacity predicate used by occupy and reconcileSeats. A
// refresh ahead of our clock still reserves capacity but grants no access.
func unexpiredSeats(ctx context.Context, tx *sql.Tx, space, id string, now int64) ([]occupied, error) {
	rows, err := tx.QueryContext(ctx, `SELECT binding_id,installation_id,session_generation,key_version,started_at,refreshed_at,expires_at,grace_until
 FROM license_leases WHERE space_id=? AND license_id=? AND expires_at>? ORDER BY started_at,binding_id`, space, id, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []occupied
	for rows.Next() {
		var v occupied
		if err := rows.Scan(&v.binding, &v.installation, &v.session, &v.version, &v.since, &v.last, &v.until, &v.grace); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// These exact installation IDs form part of review and are checked again
// at commit. A routine refresh does not change a continuous holder's rank.
func planDisplacement(ctx context.Context, tx *sql.Tx, space string, o *operation) error {
	c := o.Change
	switch c.Action {
	case "limits", "shorten", "ban", "revoke", "archive", "transfer", "unbind", "entitlements", "reconfirm":
	default:
		return nil
	}
	all, err := unexpiredSeats(ctx, tx, space, c.ID, o.now)
	if err != nil {
		return err
	}
	// During a clock rollback, never rank a hidden holder against the
	// reviewed installations or truncate a lease before its last refresh.
	rank := c.Limits != nil && c.Limits.SeatLimit > 0 && len(all) > c.Limits.SeatLimit
	truncate := c.Action == "shorten" && o.next.ExpiresAt > o.now
	for i, v := range all {
		if v.last > o.now {
			if rank || truncate || c.Action == "reconfirm" {
				return access.ErrConflict
			}
			continue
		}
		if c.BindingID != "" && c.BindingID != v.binding {
			continue
		}
		o.Occupied = append(o.Occupied, v.installation)
		// Online feature decisions re-read the current entitlements. No
		// binding or seat must move just because the allowance changed.
		if c.Action == "entitlements" {
			continue
		}
		if c.Limits != nil && (c.Limits.SeatLimit == 0 || i < c.Limits.SeatLimit) {
			continue
		}
		if c.Action == "shorten" && o.next.ExpiresAt > o.now {
			continue
		}
		o.Displaced = append(o.Displaced, v.installation)
	}
	return nil
}

func reconcileSeats(ctx context.Context, tx *sql.Tx, r contract.Recall) error {
	if r.Reason == "limits" {
		if r.SeatLimit <= 0 {
			return nil
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM license_leases WHERE space_id=? AND license_id=? AND binding_id IN
 (SELECT binding_id FROM license_leases WHERE space_id=? AND license_id=? AND expires_at>?
 ORDER BY started_at,binding_id LIMIT -1 OFFSET ?)`, r.Space, r.LicenseID, r.Space, r.LicenseID, r.At, r.SeatLimit)
		return err
	}
	if r.Reason == "shorten" && r.ExpiresAt > r.At {
		_, err := tx.ExecContext(ctx, `UPDATE license_leases SET expires_at=min(expires_at,?),grace_until=min(grace_until,?)
 WHERE space_id=? AND license_id=? AND expires_at>?`, r.ExpiresAt, r.ExpiresAt, r.Space, r.LicenseID, r.At)
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM license_leases WHERE space_id=? AND license_id=? AND (?='' OR binding_id=?)`,
		r.Space, r.LicenseID, r.BindingID, r.BindingID)
	return err
}

package app

import (
	"context"
	"database/sql"

	identity "github.com/Yui100901/matrestra/internal/modules/identity/contract"
	"github.com/Yui100901/matrestra/internal/modules/licenses/contract"
)

// Reconciliation and disabling commercial admission both discard ephemeral
// seats. A normal restart does neither.
func ClearSeats(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM license_leases")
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

func holders(ctx context.Context, tx *sql.Tx, space, id string, now int64) ([]occupied, error) {
	rows, err := tx.QueryContext(ctx, `SELECT binding_id,installation_id,session_generation,key_version,started_at,refreshed_at,expires_at,grace_until
 FROM license_leases WHERE space_id=? AND license_id=? AND refreshed_at<=? AND expires_at>? ORDER BY started_at,binding_id`, space, id, now, now)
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
	case "limits", "shorten", "ban", "revoke", "archive", "transfer", "unbind":
	default:
		return nil
	}
	all, err := holders(ctx, tx, space, c.ID, o.now)
	if err != nil {
		return err
	}
	for i, v := range all {
		if c.BindingID != "" && c.BindingID != v.binding {
			continue
		}
		o.Occupied = append(o.Occupied, v.installation)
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

package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/licenses/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/store"
)

type binding struct {
	api.LicenseBinding
	Device, License, Product string
}

func readBinding(row interface{ Scan(...any) error }) (binding, error) {
	var b binding
	err := row.Scan(&b.ID, &b.License, &b.Product, &b.InstallationID, &b.Device, &b.Generation, &b.BoundAt, &b.ReactivationRequired)
	return b, err
}

func primary(ctx context.Context, tx *sql.Tx, space, id string) (binding, error) {
	b, err := readBinding(store.Repeated(tx).QueryRowContext(ctx, `SELECT id,license_id,product_id,installation_id,device_id,generation,bound_at,reactivation_required
 FROM license_bindings WHERE space_id=? AND installation_id=? AND ended_at=0`, space, id))
	if errors.Is(err, sql.ErrNoRows) {
		return binding{}, nil
	}
	return b, err
}
func bindings(ctx context.Context, tx *sql.Tx, space, id string) ([]binding, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id,license_id,product_id,installation_id,device_id,generation,bound_at,reactivation_required
 FROM license_bindings WHERE space_id=? AND license_id=? AND ended_at=0 ORDER BY bound_at,id`, space, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []binding{}
	for rows.Next() {
		b, err := readBinding(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}
func (s *Service) bindingView(ctx context.Context, tx *sql.Tx, space, id string, now int64) ([]api.LicenseBinding, error) {
	list, err := bindings(ctx, tx, space, id)
	if err != nil {
		return nil, err
	}
	unexpired, err := unexpiredSeats(ctx, tx, space, id, now)
	if err != nil {
		return nil, err
	}
	seats := make(map[string]occupied, len(unexpired))
	for _, l := range unexpired {
		if l.last <= now {
			seats[l.binding] = l
		}
	}
	out := make([]api.LicenseBinding, 0, len(list))
	for _, b := range list {
		d, err := s.Device(ctx, tx, space, b.Device)
		if err != nil {
			return nil, err
		}
		b.Online = online(d, now)
		if l, ok := seats[b.ID]; ok && currentSeat(d, l.session, l.version, now) {
			b.SeatSince, b.LastHeartbeat, b.SeatUntil = l.since, l.last, l.until
			if l.grace > now {
				b.GraceUntil = l.grace
			}
		}
		out = append(out, b.LicenseBinding)
	}
	return out, nil
}
func bind(ctx context.Context, tx *sql.Tx, space string, v api.License, i api.Installation, now int64) (binding, error) {
	var b binding
	if err := tx.QueryRowContext(ctx, `SELECT coalesce(max(generation),0)+1 FROM license_bindings
 WHERE space_id=? AND installation_id=?`, space, i.ID).Scan(&b.Generation); err != nil {
		return b, err
	}
	b.ID, b.License, b.Product, b.InstallationID, b.Device, b.BoundAt = rand.Text(), v.ID, v.ProductID, i.ID, i.DeviceID, now
	_, err := tx.ExecContext(ctx, `INSERT INTO license_bindings(space_id,id,license_id,product_id,installation_id,device_id,generation,bound_at)
 VALUES(?,?,?,?,?,?,?,?)`, space, b.ID, b.License, b.Product, b.InstallationID, b.Device, b.Generation, now)
	return b, err
}
func end(ctx context.Context, tx *sql.Tx, space, id, reason string, now int64) error {
	result, err := tx.ExecContext(ctx, "UPDATE license_bindings SET ended_at=?,reason=? WHERE space_id=? AND id=? AND ended_at=0", now, reason, space, id)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return access.ErrConflict
	}
	return nil
}

// Record the exact current targets for confirmation. A limit below the
// existing bound count is previewable, but must be resolved explicitly.
type bindingPlan struct {
	Affected, OverLimit, Occupied, Displaced []string
	Destination                              *api.Installation
	DeviceRevision                           int64
}

func (s *Service) planBindings(ctx context.Context, tx *sql.Tx, space string, o *operation) error {
	c := o.Change
	all, err := bindings(ctx, tx, space, c.ID)
	if err != nil {
		return err
	}
	matched := false
	for idx, b := range all {
		if c.Action == "reconfirm" && b.ReactivationRequired {
			continue
		}
		if c.BindingID != "" && b.ID != c.BindingID {
			continue
		}
		matched = true
		o.Affected = append(o.Affected, b.InstallationID)
		if c.Limits != nil && c.Limits.BindingLimit > 0 && idx >= c.Limits.BindingLimit {
			o.OverLimit = append(o.OverLimit, b.InstallationID)
		}
	}
	if (c.BindingID != "" || c.Action == "reconfirm") && !matched {
		return access.ErrConflict
	}
	if c.Action != "transfer" {
		return nil
	}
	i, err := s.Installation(ctx, tx, space, c.Destination)
	if err != nil {
		return err
	}
	if i.ProductID != c.ProductID {
		return access.ErrDenied
	}
	x, err := s.Supported(ctx, tx, space, i.ID, i.ReleaseID)
	if err != nil {
		return err
	}
	d, err := s.Device(ctx, tx, space, i.DeviceID)
	if err != nil {
		return err
	}
	if d.NodeID != i.NodeID || d.State != "active" {
		return access.ErrDenied
	}
	b, err := primary(ctx, tx, space, i.ID)
	if err != nil {
		return err
	}
	if b.ID != "" {
		return access.ErrConflict
	}
	o.Destination = &i
	o.DeviceRevision = d.Revision
	o.ProductRevision = x.Product.Revision
	return nil
}

func (s *Service) recall(ctx context.Context, tx *sql.Tx, r contract.Recall) error {
	if err := reconcileSeats(ctx, tx, r); err != nil {
		return err
	}
	if s.Recall == nil {
		return nil
	}
	return s.Recall(ctx, tx, r)
}

func (s *Service) applyBindings(ctx context.Context, tx *sql.Tx, space string, o operation) error {
	c := o.Change
	v := *o.next
	reason := c.Action
	switch c.Action {
	case "renew":
		if o.Current.State != "expired" {
			return nil
		}
		reason = "expired"
	case "shorten", "limits":
	case "reconfirm":
		// Keep each installation's reservation and bound_at. An old device
		// heartbeat cannot claim a seat with either the old or guessed generation.
		result, err := tx.ExecContext(ctx, `UPDATE license_bindings SET reactivation_required=1,generation=generation+1
 WHERE space_id=? AND license_id=? AND ended_at=0 AND reactivation_required=0`, space, c.ID)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil || n != int64(len(o.Affected)) {
			return access.ErrConflict
		}
	case "transfer", "unbind":
		if err := end(ctx, tx, space, c.BindingID, c.Action, o.now); err != nil {
			return err
		}
		if o.Destination != nil {
			if _, err := bind(ctx, tx, space, v, *o.Destination, o.now); err != nil {
				return err
			}
		}
	case "ban", "revoke", "archive":
		if _, err := tx.ExecContext(ctx, `UPDATE license_bindings SET ended_at=?,reason=?
 WHERE space_id=? AND license_id=? AND ended_at=0`, o.now, c.Action, space, c.ID); err != nil {
			return err
		}
	default:
		return nil
	}
	return s.recall(ctx, tx, contract.Recall{Space: space, LicenseID: c.ID, BindingID: c.BindingID, Reason: reason, At: o.now, ExpiresAt: v.ExpiresAt, SeatLimit: v.Terms.SeatLimit})
}

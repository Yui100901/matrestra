package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	identity "github.com/Yui100901/matrestra/internal/modules/identity/contract"
	"github.com/Yui100901/matrestra/internal/modules/licenses/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Subscription reads the current binding, even after natural expiry or
// loss of a seat. It never acquires a lease or changes a license.
func (s *Service) Subscription(ctx context.Context, tx *sql.Tx, d identity.Subject, installation, release string) (contract.Subscription, error) {
	var zero contract.Subscription
	if installation == "" || release == "" {
		return zero, access.ErrInvalid
	}
	if err := s.Bus.Require(ctx, tx, "licenses"); err != nil {
		return zero, err
	}
	x, err := s.ResolveSoftware(ctx, tx, d, installation, release, false)
	if err != nil {
		return zero, err
	}
	b, err := primary(ctx, tx, d.Space, installation)
	if err != nil {
		return zero, err
	}
	now := s.Bus.Now().UnixMilli()
	if b.ID == "" || b.ReactivationRequired || b.Device != d.DeviceID || b.Product != x.Product.ID || b.BoundAt > now || d.IdleUntil <= now {
		return zero, access.ErrDenied
	}
	v, err := load(ctx, tx, d.Space, api.LicenseRef{ID: b.License, ProductID: x.Product.ID}, now)
	if err != nil {
		return zero, err
	}
	if v.ArchivedAt != 0 || v.ActivatedAt <= 0 || v.ActivatedAt > now || v.ChangedAt > now ||
		(v.State != "active" && v.State != "expired") {
		return zero, access.ErrDenied
	}
	out := contract.Subscription{
		BindingID: b.ID, BindingGeneration: b.Generation, State: v.State, AsOf: now,
		ActivatedAt: v.ActivatedAt, ExpiresAt: v.ExpiresAt, BindingLimit: v.Terms.BindingLimit,
		SeatLimit: v.Terms.SeatLimit, Entitlements: v.Terms.Entitlements,
	}
	if v.State == "active" {
		l, err := bindingAdmission(d, x, v, b, now).current(ctx, tx, d.Space)
		if err != nil {
			return zero, err
		}
		out.SeatUntil = min(l.ExpiresAt, v.ExpiresAt)
	}
	return out, nil
}

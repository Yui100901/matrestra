package app

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/Yui100901/matrestra/api"
	identity "github.com/Yui100901/matrestra/internal/modules/identity/contract"
	"github.com/Yui100901/matrestra/internal/modules/licenses/contract"
	"github.com/Yui100901/matrestra/internal/modules/licenses/domain"
	products "github.com/Yui100901/matrestra/internal/modules/products/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/store"
)

type holder struct {
	device, installation, release                string
	revision, version, session, binding, license int64
}

type admission struct {
	software products.Software
	license  api.License
	binding  binding
	holder   holder
	now      int64
}

func (s *Service) admit(ctx context.Context, tx *sql.Tx, d identity.Subject, c contract.Claim) (admission, error) {
	var a admission
	if c.InstallationID == "" || c.ReleaseID == "" || c.BindingID == "" || c.BindingGeneration < 1 {
		return a, access.ErrInvalid
	}
	if err := s.Bus.Require(ctx, tx, "licenses"); err != nil {
		return a, err
	}
	x, err := s.ResolveSoftware(ctx, tx, d, c.InstallationID, c.ReleaseID, false)
	if err != nil {
		return a, err
	}

	// Resolve the license by its binding under the SQLite writer. Read the
	// license before the binding and only then inspect or change occupancy.
	var id string
	err = store.Repeated(tx).QueryRowContext(ctx, `SELECT license_id FROM license_bindings
 WHERE space_id=? AND id=? AND product_id=? AND installation_id=? AND device_id=? AND ended_at=0 AND reactivation_required=0`,
		d.Space, c.BindingID, x.Product.ID, c.InstallationID, d.DeviceID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return a, access.ErrDenied
	}
	if err != nil {
		return a, err
	}
	now := s.Bus.Now().UnixMilli()
	v, err := load(ctx, tx, d.Space, api.LicenseRef{ProductID: x.Product.ID, ID: id}, now)
	if err != nil {
		return a, err
	}
	if !domain.Active(v, now) || v.ChangedAt > now || d.IdleUntil <= now {
		return a, access.ErrDenied
	}
	b, err := primary(ctx, tx, d.Space, c.InstallationID)
	if err != nil {
		return a, err
	}
	if b.ID != c.BindingID || b.Generation != c.BindingGeneration || b.License != id || b.BoundAt > now || b.Device != d.DeviceID {
		return a, access.ErrDenied
	}
	return bindingAdmission(d, x, v, b, now), nil
}

func bindingAdmission(d identity.Subject, x products.Software, v api.License, b binding, now int64) admission {
	who := holder{device: d.DeviceID, installation: x.Installation.ID, release: x.Installation.ReleaseID,
		revision: x.Installation.Revision, version: d.KeyVersion, session: d.Generation,
		binding: b.Generation, license: v.Generation}
	return admission{x, v, b, who, now}
}

func (a admission) current(ctx context.Context, tx *sql.Tx, space string) (contract.Lease, error) {
	var old holder
	var l contract.Lease
	err := store.Repeated(tx).QueryRowContext(ctx, `SELECT device_id,installation_id,release_id,installation_revision,
 key_version,session_generation,binding_generation,license_generation,started_at,refreshed_at,expires_at,grace_until
 FROM license_leases WHERE space_id=? AND license_id=? AND binding_id=?`,
		space, a.license.ID, a.binding.ID).Scan(&old.device, &old.installation, &old.release, &old.revision, &old.version,
		&old.session, &old.binding, &old.license, &l.StartedAt, &l.RefreshedAt, &l.ExpiresAt, &l.GraceUntil)
	if errors.Is(err, sql.ErrNoRows) {
		return contract.Lease{}, nil
	}
	if err != nil {
		return contract.Lease{}, err
	}
	if l.RefreshedAt > a.now {
		return contract.Lease{}, access.ErrDenied
	}
	if old != a.holder || l.ExpiresAt <= a.now {
		return contract.Lease{}, nil
	}
	return l, nil
}

// Heartbeat runs in the same short writer as the signed message receipt.
// A failed commit cannot produce a usable grant. No in-memory fallback.
func (s *Service) Heartbeat(ctx context.Context, tx *sql.Tx, d identity.Subject, c contract.Claim, grace bool) (contract.Lease, error) {
	var zero contract.Lease
	a, err := s.admit(ctx, tx, d, c)
	if err != nil {
		return zero, err
	}
	l, err := a.current(ctx, tx, d.Space)
	if err != nil {
		return zero, err
	}
	if l.StartedAt == 0 {
		l.StartedAt = a.now
	}
	l.RefreshedAt = a.now
	l.LicenseUntil = a.license.ExpiresAt
	l.ExpiresAt = min(a.now+contract.LeaseLifetime.Milliseconds(), l.LicenseUntil)
	l.Local = []contract.LocalFeature{}
	l.GraceUntil = 0
	for _, f := range a.software.Product.Features {
		if f.Local && !f.HighRisk && f.Access == "licensed" && slices.Contains(a.license.Terms.Entitlements, f.Entitlement) {
			l.Local = append(l.Local, contract.LocalFeature{Key: f.Key, Capability: f.Capability})
		}
	}
	if grace && a.software.Product.Grace && len(l.Local) > 0 {
		l.GraceUntil = min(l.ExpiresAt, d.IdleUntil)
	}
	if err := a.occupy(ctx, tx, d.Space, l); err != nil {
		return zero, err
	}
	return l, nil
}

func (a admission) occupy(ctx context.Context, tx *sql.Tx, space string, l contract.Lease) error {
	u := a.holder
	limit := a.license.Terms.SeatLimit
	// One row per binding. Excluding this binding from the capacity predicate
	// lets a holder refresh even at capacity, without creating an extra seat.
	result, err := store.Repeated(tx).ExecContext(ctx, `INSERT INTO license_leases
 (space_id,binding_id,license_id,device_id,installation_id,release_id,installation_revision,
 key_version,session_generation,binding_generation,license_generation,started_at,refreshed_at,expires_at,grace_until)
 SELECT ?,?,?,?,?,?,?,?,?,?,?,?,?,?,? WHERE ?=0 OR
 (SELECT count(*) FROM license_leases WHERE space_id=? AND license_id=? AND binding_id<>? AND expires_at>?)<?
 ON CONFLICT(space_id,binding_id) DO UPDATE SET
 release_id=excluded.release_id,installation_revision=excluded.installation_revision,
 key_version=excluded.key_version,session_generation=excluded.session_generation,
 binding_generation=excluded.binding_generation,license_generation=excluded.license_generation,
 started_at=excluded.started_at,refreshed_at=excluded.refreshed_at,expires_at=excluded.expires_at,
 grace_until=excluded.grace_until`,
		space, a.binding.ID, a.license.ID, u.device, u.installation, u.release, u.revision, u.version, u.session,
		u.binding, u.license, l.StartedAt, l.RefreshedAt, l.ExpiresAt, l.GraceUntil,
		limit, space, a.license.ID, a.binding.ID, a.now, limit)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return contract.ErrSeats
	}
	return nil
}

// Grant is resolved on demand for one online feature check. It does not
// extend the lease or accept a cached client assertion.
func (s *Service) Grant(ctx context.Context, tx *sql.Tx, d identity.Subject, c contract.Claim) (products.Grant, error) {
	a, err := s.admit(ctx, tx, d, c)
	if err != nil {
		return products.Grant{}, err
	}
	l, err := a.current(ctx, tx, d.Space)
	if err != nil {
		return products.Grant{}, err
	}
	return products.Grant{Space: d.Space, DeviceID: d.DeviceID, Generation: d.Generation, KeyVersion: d.KeyVersion,
		ProductID: a.license.ProductID, InstallationID: c.InstallationID, ReleaseID: c.ReleaseID, InstallationRevision: a.holder.revision,
		Entitlements: slices.Clone(a.license.Terms.Entitlements), ExpiresAt: a.license.ExpiresAt, SeatUntil: min(l.ExpiresAt, a.license.ExpiresAt)}, nil
}

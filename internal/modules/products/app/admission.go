package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	identity "github.com/Yui100901/matrestra/internal/modules/identity/contract"
	"github.com/Yui100901/matrestra/internal/modules/products/contract"
	"github.com/Yui100901/matrestra/internal/modules/products/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Supported checks the authoritative installation and publication order.
// Caller must resolve the authenticated device in this transaction.
func (s *Service) Supported(ctx context.Context, tx *sql.Tx, space, id, releaseID string) (contract.Software, error) {
	var x contract.Software
	if err := s.Bus.Require(ctx, tx, "products"); err != nil {
		return x, err
	}
	i, err := Installation(ctx, tx, space, id)
	if err != nil {
		return x, err
	}
	if i.State != "active" || i.ReleaseID != releaseID {
		return x, access.ErrDenied
	}
	p, err := Product(ctx, tx, space, i.ProductID)
	if err != nil {
		return x, err
	}
	v, err := release(ctx, tx, space, p.ID, releaseID)
	if err != nil {
		return x, err
	}
	var minimum api.Release
	if p.Minimum != "" {
		minimum, err = release(ctx, tx, space, p.ID, p.Minimum)
		if err != nil {
			return x, err
		}
	}
	if !domain.Supported(p, v, minimum) {
		return x, access.ErrDenied
	}
	return contract.Software{Product: p, Installation: i, Release: v}, nil
}

// ResolveSoftware is the common gate for registration and live requests. Registration
// requires the device authority's possession check and never confers access.
func (s *Service) ResolveSoftware(ctx context.Context, tx *sql.Tx, d identity.Subject, id, releaseID string, enroll bool) (contract.Software, error) {
	var empty contract.Software
	r, err := s.Device(ctx, tx, d.Space, d.DeviceID)
	if err != nil {
		return empty, err
	}
	if r.Subject != d {
		return empty, access.ErrDenied
	}
	now := s.Bus.Now().UnixMilli()
	if enroll {
		if r.State != "invited" || r.InviteUntil <= now || d.SessionID != "" {
			return empty, access.ErrDenied
		}
	} else if r.State != "active" || d.SessionID == "" || d.IdleUntil <= now {
		return empty, access.ErrDenied
	}
	n, err := s.Resolve(ctx, tx, d.Space, d.NodeID)
	if err != nil {
		return empty, err
	}
	if n.TypeID != d.TypeID || n.Version != d.Capability {
		return empty, access.ErrDenied
	}
	x, err := s.Supported(ctx, tx, d.Space, id, releaseID)
	if err != nil {
		return empty, err
	}
	if x.Installation.NodeID != d.NodeID || x.Installation.DeviceID != d.DeviceID {
		return empty, access.ErrDenied
	}
	return x, nil
}

// Allow is the control/feature contract. Grants are projections supplied by
// the license provider under the same transaction, never decoded wire data.
func (s *Service) Allow(ctx context.Context, tx *sql.Tx, d identity.Subject, id, releaseID, key string, version int64, grant *contract.Grant) error {
	x, err := s.ResolveSoftware(ctx, tx, d, id, releaseID, false)
	if err != nil {
		return err
	}
	if grant != nil {
		if err := s.Bus.Require(ctx, tx, "licenses"); err != nil {
			grant = nil
		}
	}
	if !allows(d, x, key, version, s.Bus.Now().UnixMilli(), grant) {
		return access.ErrDenied
	}
	return nil
}

// AllowRestricted additionally requires an exact licensed feature even if
// the product offers another, free capability of similar purpose.
func (s *Service) AllowRestricted(ctx context.Context, tx *sql.Tx, d identity.Subject, id, releaseID, key string, version int64, grant contract.Grant) error {
	if err := s.Bus.Require(ctx, tx, "licenses"); err != nil {
		return err
	}
	x, err := s.ResolveSoftware(ctx, tx, d, id, releaseID, false)
	if err != nil {
		return err
	}
	for _, f := range x.Product.Features {
		if f.Key == key && f.Capability == version && f.Access == "licensed" && allows(d, x, key, version, s.Bus.Now().UnixMilli(), &grant) {
			return nil
		}
	}
	return access.ErrDenied
}

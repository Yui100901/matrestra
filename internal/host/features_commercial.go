//go:build license || complete

package host

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	devices "github.com/Yui100901/matrestra/internal/modules/identity/app"
	identity "github.com/Yui100901/matrestra/internal/modules/identity/contract"
	licenses "github.com/Yui100901/matrestra/internal/modules/licenses/app"
	"github.com/Yui100901/matrestra/internal/modules/licenses/contract"
	software "github.com/Yui100901/matrestra/internal/modules/products/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
	"github.com/Yui100901/matrestra/protocol/device"
)

// Disabling the optional provider clears its seats atomically. Its absence
// cannot prevent ordinary device use. Actual storage errors still abort.
func deviceInvalidation(rt access.Runtime, p *devices.Providers) {
	p.Invalidate = func(ctx context.Context, tx *sql.Tx, d identity.Invalidation) error {
		if err := rt.Bus.Require(ctx, tx, "licenses"); err != nil {
			if errors.Is(err, work.ErrUnavailable) {
				return nil
			}
			return err
		}
		return licenses.DropDevice(ctx, tx, d)
	}
}

func decision(err error) (device.Code, error) {
	switch {
	case err == nil:
		return device.OK, nil
	case errors.Is(err, contract.ErrSeats):
		return device.SeatQuota, nil
	case errors.Is(err, contract.ErrQuota):
		return device.BindingQuota, nil
	case errors.Is(err, access.ErrDenied):
		return device.BusinessDenied, nil
	case errors.Is(err, access.ErrInvalid):
		return device.Invalid, nil
	case errors.Is(err, access.ErrConflict):
		return device.Conflict, nil
	case errors.Is(err, work.ErrUnavailable), errors.Is(err, work.ErrFrozen):
		return device.Unavailable, nil
	default:
		return "", err
	}
}

func deviceClaim(b device.Binding) contract.Claim {
	return contract.Claim{InstallationID: b.InstallationID, ReleaseID: b.ReleaseID, BindingID: b.BindingID, BindingGeneration: b.BindingGeneration}
}
func businessError(err error) (json.RawMessage, device.Code, error) {
	code, err := decision(err)
	return nil, code, err
}

func commercialOperations(ctx context.Context, rt access.Runtime, master []byte, identities *devices.Service) (devices.Effect, error) {
	products := productService(rt)
	identities.EnrollSoftware = func(ctx context.Context, tx *sql.Tx, d identity.Subject, ref device.SoftwareRef) (device.Code, error) {
		_, err := products.ResolveSoftware(ctx, tx, d, ref.InstallationID, ref.ReleaseID, true)
		return decision(err)
	}
	service, err := licenseService(ctx, rt, master)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, tx *sql.Tx, d identity.Subject, q device.Request) (json.RawMessage, device.Code, error) {
		switch q.Operation {
		case "activate":
			var input device.Activation
			if device.Decode(q.Body, &input) != nil {
				return nil, device.Invalid, nil
			}
			result, err := service.Activate(ctx, tx, d, contract.Activation{
				InstallationID: input.InstallationID, ReleaseID: input.ReleaseID, Key: input.Key, RequestID: input.RequestID,
			})
			if err != nil {
				return businessError(err)
			}
			body, err := json.Marshal(device.Activated{BindingID: result.BindingID, Generation: result.Generation, ExpiresAt: result.ExpiresAt})
			return body, device.OK, err
		case "subscription":
			var ref device.SoftwareRef
			if device.Decode(q.Body, &ref) != nil {
				return nil, device.Invalid, nil
			}
			v, err := service.Subscription(ctx, tx, d, ref.InstallationID, ref.ReleaseID)
			if err != nil {
				return businessError(err)
			}
			body, err := json.Marshal(device.Subscription{
				Binding: device.Binding{SoftwareRef: ref, BindingID: v.BindingID, BindingGeneration: v.BindingGeneration},
				State:   v.State, AsOf: v.AsOf, ActivatedAt: v.ActivatedAt, ExpiresAt: v.ExpiresAt, SeatUntil: v.SeatUntil,
				BindingLimit: v.BindingLimit, SeatLimit: v.SeatLimit, Entitlements: v.Entitlements,
			})
			return body, device.OK, err
		case "heartbeat":
			var input device.Heartbeat
			if device.Decode(q.Body, &input) != nil {
				return nil, device.Invalid, nil
			}
			l, err := service.Heartbeat(ctx, tx, d, deviceClaim(input.Binding), input.Grace)
			if err != nil {
				return businessError(err)
			}
			v := device.Lease{Binding: input.Binding, StartedAt: l.StartedAt, RefreshedAt: l.RefreshedAt, ExpiresAt: l.ExpiresAt,
				LicenseUntil: l.LicenseUntil, GraceUntil: l.GraceUntil, Local: []device.Feature{}}
			if l.GraceUntil > l.RefreshedAt {
				for _, f := range l.Local {
					v.Local = append(v.Local, device.Feature{Key: f.Key, Capability: f.Capability})
				}
			}
			data, err := json.Marshal(v)
			return data, device.OK, err
		case "authorize":
			var input device.Authorization
			if device.Decode(q.Body, &input) != nil || input.Feature.Key == "" || input.Feature.Capability <= 0 {
				return nil, device.Invalid, nil
			}
			var grant *software.Grant
			if input.BindingID != "" || input.BindingGeneration != 0 {
				v, err := service.Grant(ctx, tx, d, deviceClaim(input.Binding))
				if err != nil {
					return businessError(err)
				}
				grant = &v
			}
			if err := products.Allow(ctx, tx, d, input.InstallationID, input.ReleaseID, input.Feature.Key, input.Feature.Capability, grant); err != nil {
				return businessError(err)
			}
			return json.RawMessage("{}"), device.OK, nil
		default:
			return nil, device.Unsupported, nil
		}
	}, nil
}

// A device may not downgrade a protected node capability by claiming a
// product with a free feature of the same name.
func restrictedFeatures(ctx context.Context, rt access.Runtime, master []byte) (deviceGrant, error) {
	products := productService(rt)
	licenses, err := licenseService(ctx, rt, master)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, tx *sql.Tx, d identity.Subject, claim device.Authorization) (device.Code, error) {
		grant, err := licenses.Grant(ctx, tx, d, deviceClaim(claim.Binding))
		if err != nil {
			return decision(err)
		}
		return decision(products.AllowRestricted(ctx, tx, d, claim.InstallationID, claim.ReleaseID, claim.Feature.Key, claim.Feature.Capability, grant))
	}, nil
}

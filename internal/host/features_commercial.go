//go:build license

package host

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	devices "github.com/Yui100901/matrestra/internal/modules/identity/app"
	identity "github.com/Yui100901/matrestra/internal/modules/identity/contract"
	"github.com/Yui100901/matrestra/internal/modules/licenses/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
	"github.com/Yui100901/matrestra/protocol/device"
)

func decision(err error) (device.Code, error) {
	switch {
	case err == nil:
		return device.OK, nil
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

func deviceOperations(ctx context.Context, rt access.Runtime, master []byte, identities *devices.Service) (devices.Effect, error) {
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
				code, err := decision(err)
				return nil, code, err
			}
			body, err := json.Marshal(device.Activated{BindingID: result.BindingID, Generation: result.Generation, ExpiresAt: result.ExpiresAt})
			return body, device.OK, err
		default:
			return nil, device.Unsupported, nil
		}
	}, nil
}

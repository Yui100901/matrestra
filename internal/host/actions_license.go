//go:build complete

package host

import (
	"context"
	"database/sql"
	"errors"
	"strconv"

	actions "github.com/Yui100901/matrestra/internal/modules/actions/app"
	identity "github.com/Yui100901/matrestra/internal/modules/identity/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func attachActionLicense(ctx context.Context, s *actions.Service, master []byte) error {
	licenses, err := licenseService(ctx, s.Runtime, master)
	if err != nil {
		return err
	}
	products := productService(s.Runtime)
	s.License = func(ctx context.Context, tx *sql.Tx, d identity.Subject, key string) (string, error) {
		choices, err := licenses.Candidates(ctx, tx, d)
		if errors.Is(err, work.ErrUnavailable) {
			return "", actions.ErrLicense
		}
		if err != nil {
			return "", err
		}
		for _, c := range choices {
			grant, err := licenses.Grant(ctx, tx, d, c)
			if err == nil {
				err = products.AllowRestricted(ctx, tx, d, c.InstallationID, c.ReleaseID, key, d.Capability, grant)
			}
			if err == nil {
				return c.BindingID + "." + strconv.FormatInt(c.BindingGeneration, 10) + "." + strconv.FormatInt(grant.InstallationRevision, 10), nil
			}
			if !errors.Is(err, access.ErrDenied) && !errors.Is(err, work.ErrUnavailable) && !errors.Is(err, access.ErrConflict) {
				return "", err
			}
		}
		return "", actions.ErrLicense
	}
	return nil
}

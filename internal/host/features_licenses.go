//go:build license

package host

import (
	"context"

	"github.com/go-chi/chi/v5"

	licenses "github.com/Yui100901/matrestra/internal/modules/licenses/app"
	licensehttp "github.com/Yui100901/matrestra/internal/modules/licenses/http"
	products "github.com/Yui100901/matrestra/internal/modules/products/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func licenseService(ctx context.Context, rt access.Runtime, master []byte) (*licenses.Service, error) {
	key, err := rt.Bus.DB.Subkey(ctx, master, licenses.KeyPurpose)
	if err != nil {
		return nil, err
	}
	defer clear(key)
	return licenses.New(rt, licenses.Providers{Product: products.Product}, key)
}
func mountLicenses(ctx context.Context, r chi.Router, rt access.Runtime, master []byte) error {
	service, err := licenseService(ctx, rt, master)
	if err != nil {
		return err
	}
	licensehttp.Mount(r, service)
	return nil
}

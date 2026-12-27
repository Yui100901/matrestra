//go:build license || complete

package host

import (
	"context"

	"github.com/go-chi/chi/v5"

	devices "github.com/Yui100901/matrestra/internal/modules/identity/app"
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
	p := productService(rt)
	return licenses.New(rt, licenses.Providers{Product: products.Product, Installation: products.Installation, Device: devices.Record, Supported: p.Supported, ResolveSoftware: p.ResolveSoftware}, key)
}
func mountLicenses(ctx context.Context, r chi.Router, rt access.Runtime, init startup) error {
	master := init.master
	service, err := licenseService(ctx, rt, master)
	if err != nil {
		return err
	}
	init.search.Register("licenses", service.FindLicenses, "license")
	licensehttp.Mount(r, service)
	return nil
}

//go:build license || complete

package host

import (
	"context"
	"database/sql"
	"errors"

	"github.com/go-chi/chi/v5"

	catalog "github.com/Yui100901/matrestra/internal/modules/catalog/app"
	devices "github.com/Yui100901/matrestra/internal/modules/identity/app"
	licenses "github.com/Yui100901/matrestra/internal/modules/licenses/app"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/app"
	products "github.com/Yui100901/matrestra/internal/modules/products/app"
	productshttp "github.com/Yui100901/matrestra/internal/modules/products/http"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func productService(rt access.Runtime) *products.Service {
	drop := func(ctx context.Context, tx *sql.Tx, space string, ids []string) error {
		if err := rt.Bus.Require(ctx, tx, "licenses"); err != nil {
			if errors.Is(err, work.ErrUnavailable) {
				return nil
			}
			return err
		}
		return licenses.DropInstallations(ctx, tx, space, ids)
	}
	return &products.Service{Runtime: rt, Providers: products.Providers{InvalidateInstallations: drop,
		Device: devices.Record, Resolve: nodes.Resolve, Link: catalog.Link, Unlink: catalog.Unlink}}
}
func mountProducts(_ context.Context, r chi.Router, rt access.Runtime, init startup) error {
	s := productService(rt)
	s.Register(init.worker)
	init.search.RegisterNames("products", s.ProductNames)
	init.related["products"] = s.RelatedProducts
	init.search.Register("products", s.FindProducts, "product", "version")
	productshttp.Mount(r, s)
	return nil
}

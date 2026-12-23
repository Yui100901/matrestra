//go:build license

package host

import (
	"context"

	"github.com/go-chi/chi/v5"

	catalog "github.com/Yui100901/matrestra/internal/modules/catalog/app"
	devices "github.com/Yui100901/matrestra/internal/modules/identity/app"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/app"
	products "github.com/Yui100901/matrestra/internal/modules/products/app"
	productshttp "github.com/Yui100901/matrestra/internal/modules/products/http"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func productService(rt access.Runtime) *products.Service {
	return &products.Service{Runtime: rt, Providers: products.Providers{Device: devices.Record, Resolve: nodes.Resolve, Link: catalog.Link, Unlink: catalog.Unlink}}
}
func mountProducts(_ context.Context, r chi.Router, rt access.Runtime, _ []byte) error {
	productshttp.Mount(r, productService(rt))
	return nil
}
func registerProducts(w *work.Worker, rt access.Runtime) { productService(rt).Register(w) }

//go:build flows || iot || rooms || mqtt || wss || sensors || delivery || containers || ops || logs || services || ssh || projects || directory || inventory || resources || license || complete

package host

import (
	"context"
	"github.com/go-chi/chi/v5"

	catalog "github.com/Yui100901/matrestra/internal/modules/catalog/app"
	cataloghttp "github.com/Yui100901/matrestra/internal/modules/catalog/http"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func mountCatalog(_ context.Context, r chi.Router, rt access.Runtime, _ startup) error {
	cataloghttp.Mount(r, &catalog.Service{Runtime: rt})
	return nil
}

//go:build iot || rooms || mqtt || wss || sensors || delivery || containers || ops || ssh || inventory || resources || license || complete

package host

import (
	"context"

	"github.com/go-chi/chi/v5"

	catalog "github.com/Yui100901/matrestra/internal/modules/catalog/app"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/app"
	nodeshttp "github.com/Yui100901/matrestra/internal/modules/nodes/http"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func mountNodes(_ context.Context, r chi.Router, rt access.Runtime, _ startup) error {
	nodeshttp.Mount(r, &nodes.Service{Runtime: rt, Index: nodes.Index{Put: catalog.Index, ReferenceDigest: catalog.ReferenceDigest}})
	return nil
}

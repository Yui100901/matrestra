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

func mountNodes(_ context.Context, r chi.Router, rt access.Runtime, init startup) error {
	s := &nodes.Service{Runtime: rt, Index: nodes.Index{Put: catalog.Index, ReferencedBy: catalog.ReferencedBy, ReferenceDigest: catalog.ReferenceDigest}}
	init.search.Register("nodes", s.FindNodes, "node", "server")
	init.search.Register("nodes", s.FindGroups, "group")
	nodeshttp.Mount(r, s)
	return nil
}

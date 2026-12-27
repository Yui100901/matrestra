//go:build iot || rooms || flows || complete

package host

import (
	"context"

	clients "github.com/Yui100901/matrestra/internal/modules/clients/app"
	clientshttp "github.com/Yui100901/matrestra/internal/modules/clients/http"
	scenes "github.com/Yui100901/matrestra/internal/modules/scenes/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/go-chi/chi/v5"
)

func clientService(s *scenes.Service) *clients.Service {
	c := &clients.Service{Runtime: s.Runtime, Scenes: s}
	clientObservations(c)
	return c
}

func mountClients(ctx context.Context, r chi.Router, rt access.Runtime, init startup) error {
	s := clientService(init.ports.scenes)
	init.search.Register("clients", s.FindClients, "client")
	clientshttp.Mount(r, s)
	clientshttp.Open(ctx, init.public, s)
	return nil
}

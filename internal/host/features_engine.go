//go:build rooms || flows || ai || delivery || containers || engine || complete

package host

import (
	"context"
	"github.com/go-chi/chi/v5"

	engine "github.com/Yui100901/matrestra/internal/modules/engine/app"
	enginehttp "github.com/Yui100901/matrestra/internal/modules/engine/http"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func mountEngine(_ context.Context, r chi.Router, rt access.Runtime, init startup) error {
	s, err := engine.New(rt)
	if err != nil {
		return err
	}
	attachRules(s, init)
	s.Register(init.worker)
	init.search.Register("engine", s.FindGraphs, "graph")
	enginehttp.Mount(r, s)
	return nil
}

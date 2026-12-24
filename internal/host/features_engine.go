//go:build engine || complete

package host

import (
	"context"
	"github.com/go-chi/chi/v5"

	engine "github.com/Yui100901/matrestra/internal/modules/engine/app"
	enginehttp "github.com/Yui100901/matrestra/internal/modules/engine/http"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func registerEngine(w *work.Worker, rt access.Runtime) {
	s, err := engine.New(rt)
	if err != nil {
		panic(err)
	}
	s.Register(w)
}

func mountEngine(_ context.Context, r chi.Router, rt access.Runtime, _ []byte) error {
	s, err := engine.New(rt)
	if err != nil {
		return err
	}
	enginehttp.Mount(r, s)
	return nil
}

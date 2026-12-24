package aihttp

import (
	"github.com/go-chi/chi/v5"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ai/app"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
)

func Mount(r chi.Router, s *app.Service) {
	r.Get(api.Path("assistantStatus"), httpx.Get(s.Status))
	r.Post(api.Path("assistantCheck"), httpx.Post(s.Check))
}

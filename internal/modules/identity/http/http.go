package identityhttp

import (
	"github.com/Yui100901/matrestra/api"
	identityapp "github.com/Yui100901/matrestra/internal/modules/identity/app"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
	"github.com/go-chi/chi/v5"
)

func Mount(r chi.Router, s *identityapp.Service) {
	r.Get(api.Path("deviceList"), httpx.Get(s.List))
	r.Post(api.Path("deviceOverview"), httpx.Post(s.Overview))
	r.Post(api.Path("devicePreview"), httpx.Post(s.Preview))
	r.Post(api.Path("deviceReview"), httpx.Post(s.Review))
	r.Post(api.Path("deviceApply"), httpx.Post(s.Apply))
}

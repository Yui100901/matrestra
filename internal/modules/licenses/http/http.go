package licenseshttp

import (
	"github.com/go-chi/chi/v5"

	"github.com/Yui100901/matrestra/api"
	licensesapp "github.com/Yui100901/matrestra/internal/modules/licenses/app"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
)

func Mount(r chi.Router, s *licensesapp.Service) {
	r.Post(api.Path("licenseSearch"), httpx.Post(s.Search))
	r.Post(api.Path("licenseDetail"), httpx.Post(s.Detail))
	r.Post(api.Path("licenseHistory"), httpx.Post(s.History))
	r.Post(api.Path("licensePreview"), httpx.Post(s.Preview))
	r.Post(api.Path("licenseReview"), httpx.Post(s.Review))
	r.Post(api.Path("licenseApply"), httpx.Post(s.Apply))
}

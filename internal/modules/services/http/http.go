package serviceshttp

import (
	"github.com/go-chi/chi/v5"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/services/app"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
)

func Mount(r chi.Router, s *app.Service) {
	r.Get(api.Path("serviceList"), httpx.Get(s.List))
	r.Post(api.Path("serviceMatches"), httpx.Post(s.Matches))
	r.Get(api.Path("serviceNetworks"), httpx.Get(s.Networks))
	r.Post(api.Path("serviceNetworksPreview"), httpx.Post(s.PreviewNetworks))
	r.Post(api.Path("serviceNetworksApply"), httpx.Post(s.ApplyNetworks))
	r.Post(api.Path("serviceWeek"), httpx.Post(s.Week))
	r.Post(api.Path("serviceDetail"), httpx.Post(s.Detail))
	r.Post(api.Path("servicePreview"), httpx.Post(s.Preview))
	r.Post(api.Path("serviceReview"), httpx.Post(s.Review))
	r.Post(api.Path("serviceApply"), httpx.Post(s.Apply))
	r.Post(api.Path("serviceProbe"), httpx.Post(s.Probe))
}

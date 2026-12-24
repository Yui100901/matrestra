package clientshttp

import (
	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/clients/app"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
	"github.com/go-chi/chi/v5"
)

func Mount(r chi.Router, s *app.Service) {
	r.Post(api.Path("clientConsent"), httpx.Post(s.Consent))
	r.Post(api.Path("clientDecision"), httpx.Post(s.Decide))
	r.Post(api.Path("clientList"), httpx.Post(s.List))
	r.Post(api.Path("clientGrants"), httpx.Post(s.Grants))
	r.Post(api.Path("clientPreview"), httpx.Post(s.Preview))
	r.Post(api.Path("clientReview"), httpx.Post(s.Review))
	r.Post(api.Path("clientApply"), httpx.Post(s.Apply))
}

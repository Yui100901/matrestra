package vaulthttp

import (
	"github.com/Yui100901/matrestra/api"
	vaultapp "github.com/Yui100901/matrestra/internal/modules/vault/app"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
	"github.com/go-chi/chi/v5"
)

func Mount(r chi.Router, s *vaultapp.Service) {
	r.Get(api.Path("vaultList"), httpx.Get(s.List))
	r.Get(api.Path("vaultUsers"), httpx.Get(s.Users))
	r.Post(api.Path("vaultPreview"), httpx.Post(s.Preview))
	r.Post(api.Path("vaultReview"), httpx.Post(s.Review))
	r.Post(api.Path("vaultApply"), httpx.Post(s.Apply))
	r.Get(api.Path("vaultReferences"), httpx.Get(s.References))
	r.Post(api.Path("vaultProbe"), httpx.Change(s.Probe))
	r.Post(api.Path("vaultUsage"), httpx.Post(s.Usage))
	r.Post(api.Path("vaultVerifyConsumer"), httpx.Post(s.VerifyConsumer))
}

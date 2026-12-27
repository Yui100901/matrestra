package containershttp

import (
	"github.com/go-chi/chi/v5"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/app"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
)

func mountRegistry(r chi.Router, s *app.Service) {
	r.Post(api.Path("registryConfig"), httpx.Post(s.RegistryConfig))
	r.Post(api.Path("registryTarget"), httpx.Post(s.RegistryTarget))
	r.Post(api.Path("registryReview"), httpx.Post(s.RegistryReview))
	r.Post(api.Path("registryApply"), httpx.Post(s.RegistryApply))
	r.Post(api.Path("registryTags"), httpx.Post(s.RegistryTags))
}

package containershttp

import (
	"github.com/go-chi/chi/v5"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/app"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
)

func mountRegistry(r chi.Router, s *app.Service) {
	r.Post(api.Path("containerLogCheck"), httpx.Post(s.ContainerLogCheck))
	r.Post(api.Path("imageHistory"), httpx.Post(s.ImageHistory))
	r.Post(api.Path("imageBuildOrigins"), httpx.Post(s.ImageBuildOrigins))
	r.Post(api.Path("imageTransferPreview"), httpx.Post(s.ImageTransferPreview))
	r.Post(api.Path("imageTransferRetry"), httpx.Post(s.ImageTransferRetry))
	r.Post(api.Path("imageTransferHistory"), httpx.Post(s.ImageTransferHistory))
	r.Post(api.Path("registryConfig"), httpx.Post(s.RegistryConfig))
	r.Post(api.Path("registryTarget"), httpx.Post(s.RegistryTarget))
	r.Post(api.Path("registryReview"), httpx.Post(s.RegistryReview))
	r.Post(api.Path("registryApply"), httpx.Post(s.RegistryApply))
	r.Post(api.Path("registryTags"), httpx.Post(s.RegistryTags))
}

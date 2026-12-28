package containershttp

import (
	"github.com/go-chi/chi/v5"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/app"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
)

func Mount(r chi.Router, s *app.Service) {
	r.Post(api.Path("serverDocker"), httpx.Post(s.ServerDocker))
	r.Post(api.Path("serverDockerReview"), httpx.Post(s.ServerDockerReview))
	r.Post(api.Path("serverDockerApply"), httpx.Post(s.ServerDockerApply))
	r.Post(api.Path("serverDockerRecords"), httpx.Post(s.ServerDockerRecords))
	mountRegistry(r, s)
	mountArchives(r, s)
	r.Post(api.Path("imageProductVersions"), httpx.Post(s.ImageProductVersions))
	r.Post(api.Path("composeFreeze"), httpx.Post(s.FreezeCompose))
	r.Post(api.Path("composeManifest"), httpx.Post(s.ComposeManifest))
	r.Post(api.Path("containerList"), httpx.Post(s.List))
	r.Post(api.Path("containerReport"), httpx.Post(s.Report))
	r.Post(api.Path("containerInventory"), httpx.Post(s.Inventory))
	r.Post(api.Path("containerPreview"), httpx.Post(s.Preview))
	r.Post(api.Path("containerDecisionPreview"), httpx.Post(s.PreviewDecision))
	r.Post(api.Path("containerReview"), httpx.Post(s.Review))
	r.Post(api.Path("containerApply"), httpx.Post(s.Apply))
	r.Post(api.Path("containerResolve"), httpx.Post(s.Resolve))
}

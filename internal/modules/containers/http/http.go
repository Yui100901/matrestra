package containershttp

import (
	"github.com/go-chi/chi/v5"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/app"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
)

func Mount(r chi.Router, s *app.Service) {
	mountRegistry(r, s)
	mountArchives(r, s)
	r.Post(api.Path("dockerDetect"), httpx.Post(s.DetectDocker))
	r.Post(api.Path("dockerBind"), httpx.Post(s.BindDocker))
	r.Post(api.Path("containerReviews"), httpx.Post(s.ContainerReviews))
	r.Post(api.Path("containerList"), httpx.Post(s.List))
	r.Post(api.Path("containerInventory"), httpx.Post(s.Inventory))
	r.Post(api.Path("containerPreview"), httpx.Post(s.Preview))
	r.Post(api.Path("containerDecisionPreview"), httpx.Post(s.PreviewDecision))
	r.Post(api.Path("containerReview"), httpx.Post(s.Review))
	r.Post(api.Path("containerApply"), httpx.Post(s.Apply))
	r.Post(api.Path("containerResolve"), httpx.Post(s.Resolve))
}

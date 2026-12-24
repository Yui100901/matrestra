package actionshttp

import (
	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/actions/app"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
	"github.com/go-chi/chi/v5"
)

func Mount(r chi.Router, s *app.Service) {
	r.Get(api.Path("actionNodes"), httpx.Get(s.Nodes))
	r.Post(api.Path("actionPreview"), httpx.Post(s.Preview))
	r.Post(api.Path("actionReview"), httpx.Post(s.Review))
	r.Post(api.Path("actionApply"), httpx.Post(s.Apply))
	r.Post(api.Path("actionGet"), httpx.Post(s.Get))
	r.Post(api.Path("actionList"), httpx.Post(s.List))
	r.Post(api.Path("actionReviewCheck"), httpx.Post(s.ReviewCheck))
	r.Post(api.Path("actionCheck"), httpx.Post(s.CheckResult))
}

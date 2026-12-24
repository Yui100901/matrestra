package sceneshttp

import (
	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/scenes/app"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
	"github.com/go-chi/chi/v5"
)

func Mount(r chi.Router, s *app.Service) {
	r.Post(api.Path("sceneInvoke"), httpx.Post(s.Invoke))
	r.Post(api.Path("sceneGet"), httpx.Post(s.Get))
	r.Post(api.Path("sceneHistory"), httpx.Post(s.History))
	r.Post(api.Path("sceneCatalog"), httpx.Post(s.Catalog))
	r.Post(api.Path("scenePreview"), httpx.Post(s.Preview))
	r.Post(api.Path("sceneReview"), httpx.Post(s.Review))
	r.Post(api.Path("sceneApply"), httpx.Post(s.Apply))
}

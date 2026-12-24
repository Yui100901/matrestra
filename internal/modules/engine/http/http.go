package enginehttp

import (
	"github.com/go-chi/chi/v5"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/app"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
)

func Mount(r chi.Router, s *app.Service) {
	r.Get(api.Path("graphSteps"), httpx.Get(s.Catalog))
	r.Get(api.Path("graphList"), httpx.Get(s.List))
	r.Post(api.Path("graphDetail"), httpx.Post(s.Detail))
	r.Post(api.Path("graphSave"), httpx.Post(s.Save))
	r.Post(api.Path("graphPreview"), httpx.Post(s.Preview))
	r.Post(api.Path("graphPublish"), httpx.Post(s.Publish))
	r.Post(api.Path("graphVersion"), httpx.Post(s.Version))
}

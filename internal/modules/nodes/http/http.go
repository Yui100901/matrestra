package nodeshttp

import (
	"github.com/Yui100901/matrestra/api"
	nodesapp "github.com/Yui100901/matrestra/internal/modules/nodes/app"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
	"github.com/go-chi/chi/v5"
)

func Mount(r chi.Router, s *nodesapp.Service) {
	r.Get(api.Path("nodeTypes"), httpx.Get(s.Types))
	r.Post(api.Path("nodeVersion"), httpx.Post(s.Version))
	r.Post(api.Path("nodeCompare"), httpx.Post(s.Compare))
	r.Post(api.Path("nodePublish"), httpx.Post(s.Publish))
	r.Get(api.Path("nodeList"), httpx.Get(s.List))
	r.Post(api.Path("nodeDetail"), httpx.Post(s.Detail))
	r.Post(api.Path("nodePreview"), httpx.Post(s.Preview))
	r.Post(api.Path("nodeReview"), httpx.Post(s.Review))
	r.Post(api.Path("nodeSave"), httpx.Post(s.Save))
}

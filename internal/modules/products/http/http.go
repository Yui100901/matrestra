package productshttp

import (
	"github.com/go-chi/chi/v5"

	"github.com/Yui100901/matrestra/api"
	productsapp "github.com/Yui100901/matrestra/internal/modules/products/app"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
)

func Mount(r chi.Router, s *productsapp.Service) {
	r.Get(api.Path("productList"), httpx.Get(s.List))
	r.Post(api.Path("productDetail"), httpx.Post(s.Detail))
	r.Post(api.Path("productPreview"), httpx.Post(s.Preview))
	r.Post(api.Path("productReview"), httpx.Post(s.Review))
	r.Post(api.Path("productApply"), httpx.Post(s.Apply))
}

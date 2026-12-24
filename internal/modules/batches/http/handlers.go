package batcheshttp

import (
	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/batches/app"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
	"github.com/go-chi/chi/v5"
)

func Mount(r chi.Router, s *app.Service) {
	r.Post(api.Path("batchPreview"), httpx.Post(s.Preview))
	r.Post(api.Path("batchRetry"), httpx.Post(s.Retry))
	r.Post(api.Path("batchReview"), httpx.Post(s.Review))
	r.Post(api.Path("batchApply"), httpx.Post(s.Apply))
	r.Post(api.Path("batchGet"), httpx.Post(s.Get))
	r.Post(api.Path("batchList"), httpx.Post(s.List))
	r.Post(api.Path("batchTasks"), httpx.Post(s.Tasks))
	r.Post(api.Path("batchControl"), httpx.Post(s.Control))
}

package logshttp

import (
	"github.com/go-chi/chi/v5"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/logs/app"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
)

func Mount(r chi.Router, s *app.Service) {
	r.Post(api.Path("logRenew"), httpx.Change(s.Renew))
	r.Get(api.Path("logSources"), httpx.Get(s.List))
	r.Post(api.Path("logReview"), httpx.Post(s.Review))
	r.Post(api.Path("logApply"), httpx.Post(s.Apply))
	r.Post(api.Path("logTimeline"), httpx.Post(s.Timeline))
	r.Post(api.Path("logHistory"), httpx.Post(s.History))
	r.Post(api.Path("logOpen"), httpx.Post(s.Open))
	r.Post(api.Path("logPoll"), httpx.Post(s.Poll))
	r.Post(api.Path("logExport"), httpx.Post(s.Export))
	r.Post(api.Path("logClose"), httpx.Change(s.Close))
}

package noticeshttp

import (
	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/notices/app"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
	"github.com/go-chi/chi/v5"
)

func Mount(r chi.Router, s *app.Service) {
	r.Post(api.Path("noticesList"), httpx.Post(s.List))
	r.Post(api.Path("noticesRead"), httpx.Post(s.Read))
}

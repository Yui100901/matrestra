package telemetryhttp

import (
	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/telemetry/app"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
	"github.com/go-chi/chi/v5"
)

func Mount(r chi.Router, s *app.Service) {
	r.Get(api.Path("telemetryNodes"), httpx.Get(s.Nodes))
	r.Post(api.Path("telemetryRead"), httpx.Post(s.Properties))
	r.Post(api.Path("telemetryHistory"), httpx.Post(s.History))
	r.Post(api.Path("telemetryCompare"), httpx.Post(s.Compare))
	r.Post(api.Path("telemetryFields"), httpx.Post(s.ComparisonFields))
	r.Post(api.Path("telemetryEvents"), httpx.Post(s.Events))
	r.Post(api.Path("telemetryDesire"), httpx.Post(s.Desire))
}

package eventshttp

import (
	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/events/app"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
	"github.com/go-chi/chi/v5"
)

func Mount(r chi.Router, s *app.Service) {
	r.Post(api.Path("eventRecovery"), httpx.Post(s.Recovery))
	r.Post(api.Path("eventBoard"), httpx.Post(s.Board))
	r.Post(api.Path("eventSubscriptions"), httpx.Post(s.MySubscriptions))
	r.Post(api.Path("eventFeed"), httpx.Post(s.Feed))
	r.Post(api.Path("eventWindow"), httpx.Post(s.Configure))
	r.Post(api.Path("eventFollow"), httpx.Post(s.Follow))
}

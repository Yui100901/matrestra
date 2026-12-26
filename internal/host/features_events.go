//go:build iot || rooms || mqtt || wss || sensors || complete

package host

import (
	"context"

	events "github.com/Yui100901/matrestra/internal/modules/events/app"
	eventhttp "github.com/Yui100901/matrestra/internal/modules/events/http"
	devices "github.com/Yui100901/matrestra/internal/modules/identity/app"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/app"
	notices "github.com/Yui100901/matrestra/internal/modules/notices/app"
	noticehttp "github.com/Yui100901/matrestra/internal/modules/notices/http"
	telemetry "github.com/Yui100901/matrestra/internal/modules/telemetry/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/go-chi/chi/v5"
)

func noticeService(rt access.Runtime) *notices.Service {
	return &notices.Service{Runtime: rt, Resolve: nodes.Resolve}
}
func eventService(rt access.Runtime) *events.Service {
	return &events.Service{Runtime: rt, Resolve: nodes.Resolve, Inventory: nodes.ObservationInventory, Notify: noticeService(rt).Notify}
}

func mountEvents(_ context.Context, r chi.Router, rt access.Runtime, init startup) error {
	s := eventService(rt)
	if sink, ok := any(init.ports).(interface{ shareEvents(*events.Service) }); ok {
		sink.shareEvents(s)
	}
	attachEventRules(s, init)
	s.Register(init.worker)
	eventhttp.Mount(r, s)
	return nil
}

func mountNotices(_ context.Context, r chi.Router, rt access.Runtime, _ startup) error {
	noticehttp.Mount(r, noticeService(rt))
	return nil
}

func attachOverview(rt access.Runtime, src *devices.OverviewSources) {
	src.Freshness = telemetry.Freshness
	src.Unread = notices.Unread
	src.ActiveAlerts = events.ActiveAlerts
	src.Subscriptions = eventService(rt).Subscriptions
}

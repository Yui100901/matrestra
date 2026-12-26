//go:build ops || logs || services || complete

package host

import (
	"context"
	"os"

	"github.com/go-chi/chi/v5"

	"github.com/Yui100901/matrestra/api"
	catalog "github.com/Yui100901/matrestra/internal/modules/catalog/app"
	services "github.com/Yui100901/matrestra/internal/modules/services/app"
	serviceshttp "github.com/Yui100901/matrestra/internal/modules/services/http"
	"github.com/Yui100901/matrestra/internal/modules/services/probe"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func mountServices(ctx context.Context, r chi.Router, rt access.Runtime, init startup) error {
	direct, err := probe.New(os.Getenv("MATRESTRA_MONITOR_CIDRS"))
	if err != nil {
		return err
	}
	s := &services.Service{Runtime: rt, Direct: direct, Index: catalog.Index, Optional: map[string]services.Collector{}}
	if err := attachCollectors(ctx, s, init); err != nil {
		return err
	}
	if init.checks != nil {
		custom := len(direct.Allowed) > 0
		init.checks["services"] = func() []api.ModuleCheck {
			return []api.ModuleCheck{{Code: "direct_http", Ready: true}, {Code: "extra_networks", Ready: custom}}
		}
	}
	if sink, ok := any(init.ports).(interface{ shareServices(*services.Service) }); ok {
		sink.shareServices(s)
	}
	s.Register(init.worker)
	serviceshttp.Mount(r, s)
	return nil
}

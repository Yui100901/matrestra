//go:build ops || logs || services || complete

package host

import (
	"context"
	"database/sql"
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
	cases := services.NewIncidents(rt)
	if err := attachCollectors(ctx, s, cases, init); err != nil {
		return err
	}
	if adapter, ok := any(init.ports).(interface{ attachIncidentProjects(*services.Incidents) }); ok {
		adapter.attachIncidentProjects(cases)
	}
	init.checks.snapshot("services", api.ModuleCheck{Code: "direct_http", Ready: true}, configured("extra_networks", len(direct.Allowed)))
	if init.spaceChecks != nil {
		init.spaceChecks["services"] = func(ctx context.Context, tx *sql.Tx, space string) ([]api.ModuleCheck, error) {
			n, err := s.NetworkCount(ctx, tx, space)
			if err != nil {
				return nil, err
			}
			return []api.ModuleCheck{{Code: "direct_http", Ready: true}, configured("extra_networks", n)}, nil
		}
	}
	if sink, ok := any(init.ports).(interface{ shareServices(*services.Service) }); ok {
		sink.shareServices(s)
	}
	s.Register(init.worker)
	init.search.Register("services", s.FindServices, "service")
	serviceshttp.Mount(r, s)
	serviceshttp.MountIncidents(r, cases)
	return nil
}

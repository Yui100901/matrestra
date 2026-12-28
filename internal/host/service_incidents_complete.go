//go:build complete

package host

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	services "github.com/Yui100901/matrestra/internal/modules/services/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Resolve optional ports at request time. Services can be mounted before
// delivery, and the independent monitor build does not import these modules.
func (p *featurePorts) attachIncidentProjects(s *services.Incidents) {
	s.Sources["external"] = services.IncidentSource{
		Point: "delivery.artifacts",
		Nearby: func(ctx context.Context, tx *sql.Tx, a access.Subject, location api.ServiceAddress, host bool, from, to int64) ([]api.ServiceIncidentActivity, error) {
			if p == nil || p.delivery == nil {
				return nil, nil
			}
			return p.delivery.ExternalChanges(ctx, tx, a, location, host, from, to)
		},
	}
	s.Sources["containers"] = services.IncidentSource{
		Point: "containers.read",
		Lookup: func(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (api.ServiceIncidentActivity, error) {
			if p == nil || p.containers == nil {
				return api.ServiceIncidentActivity{}, access.ErrDenied
			}
			return p.containers.IncidentActivity(ctx, tx, a, id)
		},
		Nearby: func(ctx context.Context, tx *sql.Tx, a access.Subject, location api.ServiceAddress, host bool, from, to int64) ([]api.ServiceIncidentActivity, error) {
			if p == nil || p.containers == nil {
				return nil, nil
			}
			return p.containers.IncidentChanges(ctx, tx, a, location, host, from, to)
		},
	}
	s.Sources["engine"] = services.IncidentSource{
		Point: "engine.read",
		Lookup: func(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (api.ServiceIncidentActivity, error) {
			if p == nil || p.engine == nil {
				return api.ServiceIncidentActivity{}, access.ErrDenied
			}
			return p.engine.IncidentActivity(ctx, tx, a, id)
		},
	}
	s.Sources["build"] = services.IncidentSource{
		Point: "delivery.build",
		Lookup: func(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (api.ServiceIncidentActivity, error) {
			if p == nil || p.delivery == nil {
				return api.ServiceIncidentActivity{}, access.ErrDenied
			}
			return p.delivery.IncidentBuild(ctx, tx, a, id)
		},
	}
	s.Sources["deployment"] = services.IncidentSource{
		Point: "delivery.artifacts",
		Lookup: func(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (api.ServiceIncidentActivity, error) {
			if p == nil || p.delivery == nil {
				return api.ServiceIncidentActivity{}, access.ErrDenied
			}
			return p.delivery.IncidentDeployment(ctx, tx, a, id)
		},
		Nearby: func(ctx context.Context, tx *sql.Tx, a access.Subject, location api.ServiceAddress, host bool, from, to int64) ([]api.ServiceIncidentActivity, error) {
			if p == nil || p.delivery == nil {
				return nil, nil
			}
			var out []api.ServiceIncidentActivity
			err := p.delivery.IncidentChanges(ctx, tx, a, location, host, from, to, func(v api.ServiceIncidentActivity, flow string) {
				out = append(out, v)
				if flow != "" {
					out = append(out, api.ServiceIncidentActivity{ServiceIncidentTask: api.ServiceIncidentTask{Source: "engine", ID: flow}, Relation: v.Relation})
				}
			})
			return out, err
		},
	}
}

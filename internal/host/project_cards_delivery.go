//go:build delivery || containers || complete

package host

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/app"
	"github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Delivery mounts after projects. Resolve the port when a request arrives.
func attachProjectCards(s *projects.Service, ports *featurePorts) {
	s.DeliveryCards = func(ctx context.Context, tx *sql.Tx, a access.Subject, ids []string) (map[string]*api.ProjectDeliveryCard, error) {
		if ports == nil || ports.delivery == nil {
			return nil, nil
		}
		return ports.delivery.ProjectCards(ctx, tx, a, ids)
	}
	s.ServiceMatches = func(ctx context.Context, tx *sql.Tx, a access.Subject, q contract.ServiceQuery) (map[string]*api.ProjectServiceMatch, error) {
		if ports == nil || ports.delivery == nil {
			return nil, nil
		}
		var unhealthy func(string) bool
		if q.Unhealthy {
			var err error
			unhealthy, err = ports.unhealthyAddresses(ctx, tx, a)
			if err != nil || unhealthy == nil {
				return nil, err
			}
		}
		return ports.delivery.ProjectMatches(ctx, tx, a, q, unhealthy)
	}
}

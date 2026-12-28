//go:build delivery || containers || complete

package host

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Delivery mounts after projects. Resolve the port when a request arrives.
func attachProjectCards(s *projects.Service, ports *featurePorts) {
	s.MatchServices = func(ctx context.Context, tx *sql.Tx, a access.Subject, terms map[string]string, abnormal bool) (map[string]api.ProjectServiceMatch, error) {
		if ports == nil || ports.delivery == nil {
			return nil, nil
		}
		return ports.delivery.MatchServices(ctx, tx, a, terms, abnormal)
	}
	s.ServerReleases = func(ctx context.Context, tx *sql.Tx, a access.Subject, items []api.ServerProject) error {
		if ports == nil || ports.delivery == nil {
			return nil
		}
		return ports.delivery.ServerReleases(ctx, tx, a, items)
	}
	s.DeliveryCards = func(ctx context.Context, tx *sql.Tx, a access.Subject, ids []string) (map[string]*api.ProjectDeliveryCard, error) {
		if ports == nil || ports.delivery == nil {
			return nil, nil
		}
		return ports.delivery.ProjectCards(ctx, tx, a, ids)
	}
}

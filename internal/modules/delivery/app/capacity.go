package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func (s *Service) Capacity(ctx context.Context, q api.DeliveryCapacityQuery) (api.DeliveryCapacity, error) {
	var result api.DeliveryCapacity
	err := s.Run(ctx, "delivery.capacity", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if _, err := s.authorize(ctx, tx, a, q.ProjectID, ""); err != nil {
			return err
		}
		var valid bool
		result, valid = domain.Assess(q.Estimate, q.JobCredential)
		if !valid {
			return access.ErrInvalid
		}
		return nil
	})
	if err != nil {
		return api.DeliveryCapacity{}, err
	}
	return result, nil
}

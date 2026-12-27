package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// A lock is a reference to a measurement in this project, not permission to
// fetch content. Older lock metadata may not include a file count.
func (s *Service) Capacity(ctx context.Context, q api.DeliveryCapacityQuery) (api.DeliveryCapacity, error) {
	var result api.DeliveryCapacity
	err := s.Run(ctx, "delivery.capacity", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if _, err := s.authorize(ctx, tx, a, q.ProjectID, ""); err != nil {
			return err
		}
		estimate := q.Estimate
		var lock api.RepoLock
		if q.LockID != "" {
			var raw []byte
			err := tx.QueryRowContext(ctx, "SELECT metadata FROM delivery_locks WHERE space_id=? AND project_id=? AND id=?", a.Space, q.ProjectID, q.LockID).Scan(&raw)
			if errors.Is(err, sql.ErrNoRows) {
				return access.ErrConflict
			}
			if err != nil {
				return err
			}
			if json.Unmarshal(raw, &lock) != nil || lock.ProjectID != q.ProjectID || lock.ID != q.LockID {
				return access.ErrConflict
			}
			estimate.ArchiveBytes, estimate.ArchiveBytesExact = &lock.Bytes, ""
			estimate.SourceFiles, estimate.SourceFilesExact = nil, ""
			if lock.Files != nil {
				count := int64(*lock.Files)
				estimate.SourceFiles = &count
			}
		}
		var valid bool
		result, valid = domain.Assess(estimate, q.JobCredential)
		if !valid {
			return access.ErrInvalid
		}
		result.SampledAt = s.Bus.Now().UnixMilli()
		if q.LockID != "" {
			result.Source, result.LockedAt = "lock", lock.CreatedAt
		}
		return nil
	})
	if err != nil {
		return api.DeliveryCapacity{}, err
	}
	return result, nil
}

package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/tasklist"
)

func (s *Service) FreezeReviews(ctx context.Context, q api.ReviewQuery) (api.ReviewPage, error) {
	var out api.ReviewPage
	err := s.Run(ctx, "nodes.groups.reviews", "nodes.approve", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if _, err := s.ScopeFilter(ctx, tx, "nodes.read"); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT s.id,s.group_id FROM node_snapshots s JOIN node_groups g
 ON g.space_id=s.space_id AND g.id=s.group_id AND g.revision=s.revision
 WHERE s.space_id=? AND g.retired=0 AND s.reviewer IS NULL
 ORDER BY s.created_at DESC,s.id DESC`, a.Space)
		if err != nil {
			return err
		}
		out, err = tasklist.Reviews(q, rows, func(id, group string) (api.ReviewTask, error) {
			x, err := s.inspectSnapshot(ctx, tx, a, id, true)
			if err != nil {
				return api.ReviewTask{}, err
			}
			f := x.Frozen
			return api.ReviewTask{ID: f.ID, Object: f.Group.ID, Name: f.Group.Name, Kind: "freeze", CreatedAt: f.CreatedAt, CanApprove: true}, nil
		})
		return err
	})
	if err != nil {
		return api.ReviewPage{}, err
	}
	return out, nil
}

// FreezeDetail reaches pending snapshots older than the 100-item group history
// without making a snapshot identifier an authorization capability.
func (s *Service) FreezeDetail(ctx context.Context, ref api.FreezeRef) (api.FrozenGroup, error) {
	var out api.FrozenGroup
	err := s.Run(ctx, "nodes.groups.freeze_detail", "nodes.approve", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		x, err := s.inspectSnapshot(ctx, tx, a, ref.ID, true)
		if err != nil {
			return err
		}
		out = x.Frozen
		return nil
	})
	if err != nil {
		return api.FrozenGroup{}, err
	}
	return out, nil
}

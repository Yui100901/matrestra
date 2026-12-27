package app

import (
	"context"
	"database/sql"
	"slices"

	"github.com/Yui100901/matrestra/api"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/tasklist"
)

func (s *Service) ContainerReviews(ctx context.Context, q api.ReviewQuery) (api.ReviewPage, error) {
	var out api.ReviewPage
	err := s.Run(ctx, "containers.reviews", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		allow, err := tasklist.ReviewScope(ctx, tx, s.Authority, "projects.read", "delivery.read", "delivery.artifacts", "containers.read", "containers.approve", "delivery.approve")
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT id,project_id FROM containers_operations
 WHERE space_id=? AND state='pending' AND applicant!=? ORDER BY created_at DESC,id DESC`, a.Space, a.Member)
		if err != nil {
			return err
		}
		out, err = tasklist.Reviews(q, rows, func(id, project string) (api.ReviewTask, error) {
			var v api.ReviewTask
			if !allow(projects.Scope(project)) {
				return v, nil
			}
			p, err := s.read(ctx, tx, a, project)
			if err != nil {
				return v, err
			}
			o, err := load(ctx, tx, a.Space, id)
			if err != nil {
				return v, err
			}
			if o.Host.Stage != "production" || o.ProjectID != project || (o.Kind != "capture" && o.Kind != "restore" && !control(o.Kind) && !directImage(o.Kind)) {
				return v, nil
			}
			actions := s.display(ctx, tx, a, o).Actions
			return api.ReviewTask{ID: o.ID, Object: o.ProjectID, Name: p.Name, Kind: o.Kind, CreatedAt: o.CreatedAt, ExpiresAt: o.ExpiresAt,
				CanApprove: slices.Contains(actions, "approve"), CanReject: slices.Contains(actions, "reject")}, nil
		})
		return err
	})
	if err != nil {
		return api.ReviewPage{}, err
	}
	return out, nil
}

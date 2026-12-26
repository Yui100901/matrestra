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

// reviewActions is shared with the release detail. A changed request grant
// can leave rejection available. Never read artifact contents or connect to
// a target to build the inbox. The decision still revalidates the full plan.
func (s *Service) reviewActions(ctx context.Context, tx *sql.Tx, a access.Subject, r release) []string {
	if s.releaseStatus(r).State != "pending" || !distinct(a, r.Requester) {
		return nil
	}
	if s.people(ctx, tx, r, false) == nil {
		return []string{"approve", "reject"}
	}
	return []string{"reject"}
}

func (s *Service) ReleaseReviews(ctx context.Context, q api.ReviewQuery) (api.ReviewPage, error) {
	var out api.ReviewPage
	err := s.Run(ctx, "delivery.reviews", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		allow, err := tasklist.ReviewScope(ctx, tx, s.Authority, "projects.read", "delivery.read", "delivery.artifacts", "delivery.approve")
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT id,project_id FROM delivery_releases
 WHERE space_id=? AND state='pending' AND expires_at>? AND applicant!=? ORDER BY created_at DESC,id DESC`, a.Space, s.Bus.Now().UnixMilli(), a.Member)
		if err != nil {
			return err
		}
		out, err = tasklist.Reviews(q, rows, func(id, project string) (api.ReviewTask, error) {
			var v api.ReviewTask
			if !allow(projects.Scope(project)) {
				return v, nil
			}
			p, err := s.authorize(ctx, tx, a, project, "delivery.artifacts")
			if err != nil {
				return v, err
			}
			r, err := readRelease(ctx, tx, a.Space, id)
			if err != nil {
				return v, err
			}
			if r.ProjectID != project {
				return v, access.ErrDenied
			}
			actions := s.reviewActions(ctx, tx, a, r)
			v = api.ReviewTask{ID: id, Object: project, Name: p.Name, Kind: "release", CreatedAt: r.CreatedAt, ExpiresAt: r.ExpiresAt,
				CanApprove: slices.Contains(actions, "approve"), CanReject: slices.Contains(actions, "reject")}
			if r.RestoreID != "" {
				v.Kind = "rollback"
			}
			return v, nil
		})
		return err
	})
	if err != nil {
		return api.ReviewPage{}, err
	}
	return out, nil
}

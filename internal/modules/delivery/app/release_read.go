package app

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/Yui100901/matrestra/api"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func (s *Service) releaseAccess(ctx context.Context, tx *sql.Tx, a access.Subject, project string) (api.ReleasePage, error) {
	page := api.ReleasePage{Items: []api.ProductionRelease{}}
	if _, err := s.authorize(ctx, tx, a, project, "delivery.artifacts"); err != nil {
		return page, err
	}
	can := func(point string) bool { return s.Demand(ctx, tx, point, projects.Scope(project)) == nil }
	page.CanExecute = can("delivery.execute")
	page.CanRequest = can("delivery.request") && page.CanExecute
	page.CanRollback = page.CanRequest && can("delivery.rollback")
	page.CanDecide = can("delivery.approve")
	if !page.CanDecide && !page.CanExecute && !can("delivery.request") {
		return page, access.ErrDenied
	}
	return page, nil
}

func (s *Service) releaseStatus(r release) api.ProductionRelease {
	v := r.ProductionRelease
	switch v.State {
	case "preview", "approved", "pending":
		if s.Bus.Now().UnixMilli() >= v.ExpiresAt {
			v.State = "expired"
		}
	}
	return v
}

func (s *Service) Releases(ctx context.Context, q api.ReleaseQuery) (api.ReleasePage, error) {
	var out api.ReleasePage
	err := s.Run(ctx, "delivery.releases", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if q.Offset < 0 {
			return access.ErrInvalid
		}
		var err error
		out, err = s.releaseAccess(ctx, tx, a, q.ProjectID)
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT snapshot FROM delivery_releases
 WHERE space_id=? AND project_id=? AND (state!='preview' OR (applicant=? AND expires_at>?))
 ORDER BY created_at DESC,rowid DESC LIMIT 51 OFFSET ?`, a.Space, q.ProjectID, a.Member, s.Bus.Now().UnixMilli(), q.Offset)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			if len(out.Items) == 50 {
				out.More = true
				break
			}
			var raw []byte
			var r release
			if err = rows.Scan(&raw); err != nil {
				return err
			}
			if json.Unmarshal(raw, &r) != nil || r.ProjectID != q.ProjectID || r.Requester.Space != a.Space {
				return access.ErrConflict
			}
			if r.State != "preview" || r.Requester == a {
				out.Items = append(out.Items, s.releaseStatus(r))
			}
		}
		return rows.Err()
	})
	if err != nil {
		return api.ReleasePage{}, err
	}
	return out, nil
}

func (s *Service) ReleaseDetail(ctx context.Context, ref api.ReleaseRef) (api.ReleaseDetail, error) {
	out := api.ReleaseDetail{Targets: []api.Deployment{}, Actions: []string{}, Events: []api.ReleaseEvent{}}
	err := s.Run(ctx, "delivery.release_detail", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		accessPage, err := s.releaseAccess(ctx, tx, a, ref.ProjectID)
		if err != nil {
			return err
		}
		r, err := readRelease(ctx, tx, a.Space, ref.ID)
		if err != nil {
			return err
		}
		if r.ProjectID != ref.ProjectID || r.State == "preview" && r.Requester != a {
			return access.ErrDenied
		}
		out.ProductionRelease = s.releaseStatus(r)
		for _, step := range r.Steps {
			if r.JobID != "" {
				step, err = loadDispatch(ctx, tx, a.Space, step.ID)
				if err != nil {
					return err
				}
				if step.ReleaseID != r.ID || step.JobID != r.JobID || step.Input.ProjectID != r.ProjectID {
					return access.ErrConflict
				}
			}
			out.Targets = append(out.Targets, step.Deployment)
		}
		if a == r.Requester {
			switch out.State {
			case "preview":
				if accessPage.CanRequest && s.people(ctx, tx, r, false) == nil {
					out.Actions = append(out.Actions, "request")
				}
			case "approved", "pending":
				if out.State == "approved" && accessPage.CanExecute && s.people(ctx, tx, r, true) == nil {
					out.Actions = append(out.Actions, "execute")
				}
				out.Actions = append(out.Actions, "withdraw")
			}
		} else if out.State == "pending" && accessPage.CanDecide && distinct(a, r.Requester) {
			if s.people(ctx, tx, r, false) == nil {
				out.Actions = append(out.Actions, "approve")
			}
			out.Actions = append(out.Actions, "reject")
		}
		out.Checks, err = artifactChecks(ctx, tx, a.Space, r.ArtifactID)
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, "SELECT id,at,actor,action,detail FROM delivery_release_log WHERE space_id=? AND release_id=? ORDER BY at,rowid", a.Space, r.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var event api.ReleaseEvent
			if err = rows.Scan(&event.ID, &event.At, &event.Actor, &event.Action, &event.Detail); err != nil {
				return err
			}
			out.Events = append(out.Events, event)
		}
		return rows.Err()
	})
	if err != nil {
		return api.ReleaseDetail{}, err
	}
	return out, nil
}

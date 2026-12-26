package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Yui100901/matrestra/api"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

const recentLimit = 3

// Overview never executes a plan. Each category uses the same live project
// and machine checks as its detail endpoint, before truncating visible rows.
func (s *Service) Overview(ctx context.Context, q api.DeliveryOverviewQuery) (api.DeliveryOverview, error) {
	out := api.DeliveryOverview{
		ProjectID: q.ProjectID, Builds: []api.DeliveryActivity{},
		Deployments: []api.DeliveryActivity{}, Releases: []api.DeliveryActivity{},
	}
	err := s.Run(ctx, "delivery.overview", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if _, err := s.authorize(ctx, tx, a, q.ProjectID, ""); err != nil {
			return err
		}
		scope := projects.Scope(q.ProjectID)
		out.CanBuild = s.Demand(ctx, tx, "delivery.build", scope) == nil
		out.CanReadArtifacts = s.Demand(ctx, tx, "delivery.artifacts", scope) == nil
		if out.CanReadArtifacts {
			page, err := s.releaseAccess(ctx, tx, a, q.ProjectID)
			if err != nil && !errors.Is(err, access.ErrDenied) {
				return err
			}
			out.CanReadReleases = err == nil
			out.CanRollback = err == nil && page.CanRollback
		}
		if q.AccessOnly {
			return nil
		}
		if out.CanBuild {
			if err := s.recentBuilds(ctx, tx, a, &out); err != nil {
				return err
			}
		}
		if out.CanReadArtifacts {
			if err := s.recentDeployments(ctx, tx, a, &out); err != nil {
				return err
			}
		}
		if out.CanReadReleases {
			return s.recentReleases(ctx, tx, a, &out)
		}
		return nil
	})
	if err != nil {
		return api.DeliveryOverview{}, err
	}
	return out, nil
}

func (s *Service) recentBuilds(ctx context.Context, tx *sql.Tx, a access.Subject, out *api.DeliveryOverview) error {
	rows, err := tx.QueryContext(ctx, `SELECT id,status,started_at,
 json_extract(CAST(result AS TEXT),'$.profileId'),json_extract(CAST(result AS TEXT),'$.nodeId')
 FROM delivery_builds WHERE space_id=? AND project_id=?
 AND json_extract(CAST(result AS TEXT),'$.projectId')=project_id AND json_extract(CAST(result AS TEXT),'$.id')=id
 ORDER BY started_at DESC,id`, a.Space, out.ProjectID)
	if err != nil {
		return err
	}
	defer rows.Close()
	visible := map[buildKey]bool{}
	for len(out.Builds) < recentLimit && rows.Next() {
		var v api.DeliveryActivity
		k := buildKey{project: out.ProjectID}
		if err = rows.Scan(&v.ID, &v.Status, &v.At, &k.profile, &k.node); err != nil {
			return err
		}
		if _, ok := visible[k]; !ok {
			_, err := s.buildName(ctx, tx, a, k)
			if err != nil && !errors.Is(err, access.ErrDenied) && !errors.Is(err, access.ErrConflict) {
				return err
			}
			visible[k] = err == nil
		}
		if visible[k] {
			out.Builds = append(out.Builds, v)
		}
	}
	return rows.Err()
}

func (s *Service) recentDeployments(ctx context.Context, tx *sql.Tx, a access.Subject, out *api.DeliveryOverview) error {
	if s.Use == nil {
		return nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT id,snapshot FROM delivery_deployments
 WHERE space_id=? AND project_id=? ORDER BY created_at DESC,id`, a.Space, out.ProjectID)
	if err != nil {
		return err
	}
	defer rows.Close()
	visible := map[api.ProjectUse]bool{}
	for len(out.Deployments) < recentLimit && rows.Next() {
		var id string
		var raw []byte
		var d deployment
		if err = rows.Scan(&id, &raw); err != nil {
			return err
		}
		if json.Unmarshal(raw, &d) != nil || d.ID != id || d.Input.ProjectID != out.ProjectID {
			return access.ErrConflict
		}
		machine := d.Target.Machine
		if _, ok := visible[machine]; !ok {
			visible[machine] = s.Use(ctx, tx, a, machine) == nil
		}
		if visible[machine] {
			out.Deployments = append(out.Deployments, api.DeliveryActivity{ID: d.ID, Status: d.Status, At: d.CreatedAt})
		}
	}
	return rows.Err()
}

func (s *Service) recentReleases(ctx context.Context, tx *sql.Tx, a access.Subject, out *api.DeliveryOverview) error {
	// Unsaved previews are not approvals, even for their creator.
	rows, err := tx.QueryContext(ctx, `SELECT id,snapshot FROM delivery_releases
 WHERE space_id=? AND project_id=? AND state!='preview' ORDER BY created_at DESC,rowid DESC LIMIT ?`,
		a.Space, out.ProjectID, recentLimit)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var raw []byte
		var r release
		if err = rows.Scan(&id, &raw); err != nil {
			return err
		}
		if json.Unmarshal(raw, &r) != nil || r.ID != id || r.ProjectID != out.ProjectID || r.Requester.Space != a.Space || r.State == "preview" {
			return access.ErrConflict
		}
		v := s.releaseStatus(r)
		out.Releases = append(out.Releases, api.DeliveryActivity{ID: v.ID, Status: v.State, At: v.CreatedAt, Rollback: v.RestoreID != ""})
	}
	return rows.Err()
}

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
		Deployments: []api.DeliveryActivity{},
	}
	err := s.LocalRead(ctx, "delivery.overview", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if len(q.Environment) > 128 {
			return access.ErrInvalid
		}
		if _, err := s.authorize(ctx, tx, a, q.ProjectID, ""); err != nil {
			return err
		}
		scope := projects.Scope(q.ProjectID)
		out.CanBuild = s.Demand(ctx, tx, "delivery.build", scope) == nil
		out.CanReadArtifacts = s.Demand(ctx, tx, "delivery.artifacts", scope) == nil
		if q.AccessOnly {
			return nil
		}
		if out.CanBuild {
			if err := s.recentBuilds(ctx, tx, a, q.Environment, &out); err != nil {
				return err
			}
		}
		if out.CanReadArtifacts {
			if err := s.recentDeployments(ctx, tx, a, q.Environment, &out); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return api.DeliveryOverview{}, err
	}
	return out, nil
}

func (s *Service) recentBuilds(ctx context.Context, tx *sql.Tx, a access.Subject, environment string, out *api.DeliveryOverview) error {
	// Resolve the original profile revision before limiting. A later edit can
	// assign the same builder to a different environment.
	rows, err := tx.QueryContext(ctx, `SELECT id,status,started_at,
 json_extract(CAST(result AS TEXT),'$.profileId'),json_extract(CAST(result AS TEXT),'$.nodeId'),
 coalesce(json_extract(CAST(result AS TEXT),'$.runId'),'')
 FROM delivery_builds b WHERE space_id=?1 AND project_id=?2
 AND json_extract(CAST(result AS TEXT),'$.projectId')=project_id AND json_extract(CAST(result AS TEXT),'$.id')=id
 AND (?3='' OR EXISTS (SELECT 1 FROM delivery_profiles p
 WHERE p.space_id=b.space_id AND p.project_id=b.project_id
 AND p.id=json_extract(CAST(b.result AS TEXT),'$.profileId')
 AND p.revision=json_extract(CAST(b.result AS TEXT),'$.profileRevision')
 AND json_extract(CAST(p.snapshot AS TEXT),'$.Definition.machine.target')=json_extract(CAST(b.result AS TEXT),'$.nodeId')
 AND json_extract(CAST(p.snapshot AS TEXT),'$.Definition.machine.environment')=?3))
 ORDER BY started_at DESC,rowid DESC`, a.Space, out.ProjectID, environment)
	if err != nil {
		return err
	}
	defer rows.Close()
	visible := map[buildKey]string{}
	for len(out.Builds) < recentLimit && rows.Next() {
		var v api.DeliveryActivity
		var run string
		k := buildKey{project: out.ProjectID}
		if err = rows.Scan(&v.ID, &v.Status, &v.At, &k.profile, &k.node, &run); err != nil {
			return err
		}
		if _, ok := visible[k]; !ok {
			name, err := s.buildName(ctx, tx, a, k)
			if err != nil && !errors.Is(err, access.ErrDenied) && !errors.Is(err, access.ErrConflict) {
				return err
			}
			visible[k] = name
		}
		if v.Name = visible[k]; v.Name != "" {
			v.Run = s.attemptLink(ctx, tx, a, out.ProjectID, v, run)
			out.Builds = append(out.Builds, v)
		}
	}
	return rows.Err()
}

func (s *Service) recentDeployments(ctx context.Context, tx *sql.Tx, a access.Subject, environment string, out *api.DeliveryOverview) error {
	if s.Use == nil {
		return nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT id,snapshot FROM delivery_deployments
 WHERE space_id=? AND project_id=? ORDER BY created_at DESC,rowid DESC`, a.Space, out.ProjectID)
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
		if environment != "" && machine.Environment != environment {
			continue
		}
		if _, ok := visible[machine]; !ok {
			visible[machine] = s.Use(ctx, tx, a, machine) == nil
		}
		if visible[machine] {
			out.Deployments = append(out.Deployments, s.deploymentActivity(ctx, tx, a, d))
		}
	}
	return rows.Err()
}

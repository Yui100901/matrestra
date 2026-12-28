package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/tasklist"
)

// A build is readable only with current project, build and machine rights.
// Do not use the historical machine binding to authorize a read.
type buildKey struct{ project, profile, node string }

func (s *Service) buildName(ctx context.Context, tx *sql.Tx, a access.Subject, k buildKey) (string, error) {
	project, err := s.authorize(ctx, tx, a, k.project, "delivery.build")
	if err != nil {
		return "", err
	}
	profile, err := currentProfile(ctx, tx, a.Space, k.profile)
	if errors.Is(err, access.ErrConflict) {
		return "", access.ErrDenied
	}
	if err != nil {
		return "", err
	}
	p := profile.Definition
	if p.ProjectID != k.project || p.Machine.Target != k.node || s.Use == nil {
		return "", access.ErrDenied
	}
	if err := s.Use(ctx, tx, a, p.Machine); err != nil {
		return "", err
	}
	return project.Name + " · " + p.Name, nil
}

func (s *Service) Tasks(ctx context.Context, q api.TaskQuery) (api.TaskPage, error) {
	var out api.TaskPage
	err := s.LocalRead(ctx, "delivery.tasks", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		for _, p := range []string{"delivery.read", "delivery.build", "projects.read"} {
			if _, err := s.ScopeFilter(ctx, tx, p); err != nil {
				return err
			}
		}
		readable := map[buildKey]string{}
		var err error
		if err := tasklist.Validate(q); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT id,project_id,status,updated_at,
 json_extract(CAST(result AS TEXT),'$.profileId'),json_extract(CAST(result AS TEXT),'$.nodeId'),
 json_extract(CAST(result AS TEXT),'$.actor') FROM delivery_builds
 WHERE space_id=?1 AND (?2=0 OR (updated_at,id)<(?2,?3)) ORDER BY updated_at DESC,id DESC`, a.Space, q.Before, q.ID)
		if err != nil {
			return err
		}
		out, err = tasklist.Read(q, rows, func(rows *sql.Rows) (api.TaskSummary, error) {
			var v api.TaskSummary
			var k buildKey
			if err := rows.Scan(&v.ID, &k.project, &v.Status, &v.UpdatedAt, &k.profile, &k.node, &v.Actor); err != nil {
				return api.TaskSummary{}, err
			}
			switch v.Status {
			case "review":
				v.State = "pending"
			case "success":
				v.State = "finished"
			default:
				v.State = "failed"
			}
			if q.State != "" && q.State != v.State {
				return api.TaskSummary{}, nil
			}
			_, ok := readable[k]
			if !ok {
				name, err := s.buildName(ctx, tx, a, k)
				if err != nil && !errors.Is(err, access.ErrDenied) {
					return api.TaskSummary{}, err
				}
				readable[k] = name
			}
			v.Name = readable[k]
			if v.Name == "" {
				return api.TaskSummary{}, nil
			}
			v.Object = k.project
			return v, nil
		})
		return err
	})
	if err != nil {
		return api.TaskPage{}, err
	}
	return out, nil
}

// BuildDetail resolves a specific id even after it leaves the latest 50.
func (s *Service) BuildDetail(ctx context.Context, in api.ProjectBuildRef) (api.BuildResult, error) {
	var out api.BuildResult
	err := s.LocalRead(ctx, "delivery.build_detail", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var raw []byte
		err := tx.QueryRowContext(ctx, "SELECT result FROM delivery_builds WHERE space_id=? AND project_id=? AND id=?", a.Space, in.ProjectID, in.ID).Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			return access.ErrDenied
		}
		if err != nil {
			return err
		}
		if err := json.Unmarshal(raw, &out); err != nil {
			return err
		}
		if out.ID != in.ID || out.ProjectID != in.ProjectID {
			return access.ErrDenied
		}
		_, err = s.buildName(ctx, tx, a, buildKey{out.ProjectID, out.ProfileID, out.NodeID})
		return err
	})
	if err != nil {
		return api.BuildResult{}, err
	}
	return out, nil
}

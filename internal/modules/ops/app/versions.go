package app

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ops/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Visibility of an older server list never implies access to the plan today,
// or vice versa. Recompute the scope for both on every request.
func (s *Service) planAccess(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (api.OpsDefinition, access.Filter, error) {
	allow, err := s.ScopeFilter(ctx, tx, "ops.read")
	if err != nil {
		return api.OpsDefinition{}, nil, err
	}
	f, err := read[snapshot](tx.QueryRowContext(ctx, "SELECT snapshot FROM ops_plans WHERE space_id=? AND id=? AND member=?", a.Space, id, a.Member))
	if err != nil {
		return api.OpsDefinition{}, nil, err
	}
	d := f.Change.Definition
	if d.ID != id || len(d.Nodes) == 0 || !visible(allow, d) {
		return api.OpsDefinition{}, nil, access.ErrDenied
	}
	return d, allow, nil
}

// Revision is the exclusive upper cursor. Zero starts at the newest save.
func (s *Service) Versions(ctx context.Context, in api.OpsRef) (api.OpsVersionPage, error) {
	out := api.OpsVersionPage{Items: []api.OpsVersion{}}
	err := s.LocalRead(ctx, "ops.list", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if !domain.ID.MatchString(in.ID) || in.Revision < 0 {
			return access.ErrInvalid
		}
		current, allow, err := s.planAccess(ctx, tx, a, in.ID)
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT revision,created_at,definition FROM ops_plan_versions
 WHERE space_id=? AND plan_id=? AND member=? AND revision<=? AND (?5=0 OR revision<?5)
 ORDER BY revision DESC`, a.Space, in.ID, a.Member, current.Revision, in.Revision)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var revision, at int64
			var raw []byte
			if err := rows.Scan(&revision, &at, &raw); err != nil {
				return err
			}
			var d api.OpsDefinition
			if err := json.Unmarshal(raw, &d); err != nil {
				return err
			}
			if d.ID != in.ID || d.Revision != revision || len(d.Nodes) == 0 || !visible(allow, d) {
				continue
			}
			if len(out.Items) == planPageSize {
				out.More = true
				break
			}
			out.Items = append(out.Items, api.OpsVersion{OpsRef: d.OpsRef, Kind: d.Kind, Name: d.Name,
				Targets: len(d.Nodes), Scheduled: d.Cron != "", CreatedAt: at})
		}
		return rows.Err()
	})
	if err != nil {
		return api.OpsVersionPage{}, err
	}
	return out, nil
}

func (s *Service) Version(ctx context.Context, in api.OpsRef) (api.OpsDefinition, error) {
	var out api.OpsDefinition
	err := s.LocalRead(ctx, "ops.detail", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if !domain.ID.MatchString(in.ID) || in.Revision < 1 {
			return access.ErrInvalid
		}
		current, allow, err := s.planAccess(ctx, tx, a, in.ID)
		if err != nil {
			return err
		}
		d, err := read[api.OpsDefinition](tx.QueryRowContext(ctx, `SELECT definition FROM ops_plan_versions
 WHERE space_id=? AND plan_id=? AND member=? AND revision=?`, a.Space, in.ID, a.Member, in.Revision))
		if err != nil {
			return err
		}
		if d.OpsRef != in || in.Revision > current.Revision || len(d.Nodes) == 0 || !visible(allow, d) {
			return access.ErrDenied
		}
		if d.Kind == "read" || d.Kind == "write" {
			files, err := s.ScopeFilter(ctx, tx, domain.Point(d.Kind))
			if err != nil || !visible(files, d) {
				return access.ErrDenied
			}
		}
		out = d
		return nil
	})
	if err != nil {
		return api.OpsDefinition{}, err
	}
	return out, nil
}

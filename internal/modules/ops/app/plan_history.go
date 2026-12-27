package app

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ops/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// A plan may have been edited since execution. The current plan's grants
// never authorize additional targets from an older snapshot.
func planRun(raw []byte, a access.Subject, allow access.Filter, plan string) (api.OpsSummary, bool, error) {
	var r struct {
		Summary api.OpsSummary
		Frozen  struct {
			Change struct{ Definition api.OpsDefinition }
		}
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return api.OpsSummary{}, false, err
	}
	d := r.Frozen.Change.Definition
	if d.ID != plan || r.Summary.PlanID != plan || r.Summary.Member != a.Member || len(d.Nodes) == 0 || !visible(allow, d) {
		return api.OpsSummary{}, false, nil
	}
	return r.Summary, true, nil
}

// Older plan runs must remain reachable without expanding the space-wide
// history. Walk its index once and read snapshots only for missing plans.
func earlierRuns(ctx context.Context, tx *sql.Tx, a access.Subject, allow access.Filter, page *api.OpsPage, oldest api.OpsSummary) error {
	missing := make(map[string]bool, len(page.Plans))
	for _, p := range page.Plans {
		missing[p.Definition.ID] = true
	}
	for _, v := range page.Runs {
		delete(missing, v.PlanID)
	}
	if len(missing) == 0 {
		return nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT plan_id,id FROM ops_runs
 WHERE space_id=? AND member=? AND plan_id<>''
 AND (started_at<? OR (started_at=? AND id>?)) ORDER BY started_at DESC,id`, a.Space, a.Member, oldest.StartedAt, oldest.StartedAt, oldest.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for len(missing) > 0 && rows.Next() {
		var plan, id string
		if err := rows.Scan(&plan, &id); err != nil {
			return err
		}
		if !missing[plan] {
			continue
		}
		var raw []byte
		if err := tx.QueryRowContext(ctx, "SELECT snapshot FROM ops_runs WHERE space_id=? AND id=?", a.Space, id).Scan(&raw); err != nil {
			return err
		}
		v, ok, err := planRun(raw, a, allow, plan)
		if err != nil {
			return err
		}
		if ok {
			page.EarlierRuns = append(page.EarlierRuns, v)
			delete(missing, plan)
		}
	}
	return rows.Err()
}

const planPageSize = 20

func (s *Service) PlanRuns(ctx context.Context, in api.OpsPlanQuery) (api.OpsPlanPage, error) {
	out := api.OpsPlanPage{Items: []api.OpsSummary{}}
	err := s.Run(ctx, "ops.list", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if !domain.ID.MatchString(in.Plan.ID) || in.Plan.Revision < 1 || in.Before < 0 || (in.Before == 0) != (in.ID == "") || in.ID != "" && !domain.ID.MatchString(in.ID) {
			return access.ErrInvalid
		}
		allow, err := s.ScopeFilter(ctx, tx, "ops.read")
		if err != nil {
			return err
		}
		f, err := read[snapshot](tx.QueryRowContext(ctx, "SELECT snapshot FROM ops_plans WHERE space_id=? AND id=? AND member=?", a.Space, in.Plan.ID, a.Member))
		if err != nil {
			return err
		}
		d := f.Change.Definition
		if d.ID != in.Plan.ID || !visible(allow, d) {
			return access.ErrDenied
		}
		if d.Revision != in.Plan.Revision {
			return access.ErrConflict
		}
		rows, err := tx.QueryContext(ctx, `SELECT snapshot FROM ops_runs
 WHERE space_id=?1 AND member=?2 AND plan_id=?3
 AND (?4=0 OR started_at<?4 OR (started_at=?4 AND id>?5)) ORDER BY started_at DESC,id`, a.Space, a.Member, d.ID, in.Before, in.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var raw []byte
			if err := rows.Scan(&raw); err != nil {
				return err
			}
			v, ok, err := planRun(raw, a, allow, d.ID)
			if err != nil {
				return err
			}
			if !ok {
				continue
			}
			if len(out.Items) == planPageSize {
				out.More = true
				break
			}
			out.Items = append(out.Items, v)
		}
		return rows.Err()
	})
	if err != nil {
		return api.OpsPlanPage{}, err
	}
	return out, nil
}

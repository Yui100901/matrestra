package app

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ops/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

const tickSelect = `SELECT t.plan_id,t.name,t.due,t.at,t.status,t.run_id,t.plan_revision,r.snapshot,v.definition
 FROM ops_ticks t
 LEFT JOIN ops_runs r ON r.space_id=t.space_id AND r.member=t.member AND r.plan_id=t.plan_id AND r.id=t.run_id
 LEFT JOIN ops_plan_versions v ON t.run_id='' AND v.space_id=t.space_id AND v.plan_id=t.plan_id AND v.member=t.member AND v.revision=t.plan_revision`

// Current-plan access alone never authorizes old targets. For a skipped
// tick we need the saved version, for a launched tick the actual frozen run.
func readTick(rows *sql.Rows, a access.Subject, allow access.Filter) (api.OpsTick, bool, error) {
	var tick api.OpsTick
	var raw, saved []byte
	if err := rows.Scan(&tick.PlanID, &tick.Name, &tick.Due, &tick.At, &tick.Status, &tick.RunID, &tick.Revision, &raw, &saved); err != nil {
		return tick, false, err
	}
	if tick.RunID != "" {
		if len(raw) == 0 {
			return tick, false, nil
		}
		summary, ok, err := planRun(raw, a, allow, tick.PlanID)
		return tick, ok && summary.ID == tick.RunID && summary.Due == tick.Due, err
	}
	// Older rows without a run or a known revision cannot be re-authorized.
	if tick.Revision < 1 || len(saved) == 0 {
		return tick, false, nil
	}
	var d api.OpsDefinition
	if err := json.Unmarshal(saved, &d); err != nil {
		return tick, false, err
	}
	return tick, d.ID == tick.PlanID && d.Revision == tick.Revision && d.Name == tick.Name && len(d.Nodes) > 0 && visible(allow, d), nil
}

func (s *Service) PlanTicks(ctx context.Context, in api.OpsTickQuery) (api.OpsTickPage, error) {
	out := api.OpsTickPage{Items: []api.OpsTick{}}
	err := s.LocalRead(ctx, "ops.list", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if !domain.ID.MatchString(in.Plan.ID) || in.Plan.Revision < 1 || in.Before < 0 {
			return access.ErrInvalid
		}
		d, allow, err := s.planAccess(ctx, tx, a, in.Plan.ID)
		if err != nil {
			return err
		}
		if d.Revision != in.Plan.Revision {
			return access.ErrConflict
		}
		const planTicks = tickSelect + `
 WHERE t.space_id=?1 AND t.member=?2 AND t.plan_id=?3 AND (?4=0 OR t.due<?4)
 ORDER BY t.due DESC`
		rows, err := tx.QueryContext(ctx, planTicks, a.Space, a.Member, d.ID, in.Before)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			v, ok, err := readTick(rows, a, allow)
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
		return api.OpsTickPage{}, err
	}
	return out, nil
}

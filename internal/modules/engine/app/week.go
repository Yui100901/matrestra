package app

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/calendar"
)

func (s *Service) Week(ctx context.Context, q api.WeekQuery) (api.ScheduleWeek, error) {
	days, err := calendar.Bounds(q)
	if err != nil {
		return api.ScheduleWeek{}, err
	}
	var items []api.Schedule
	err = s.LocalRead(ctx, "engine.week", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		allow, err := s.ScopeFilter(ctx, tx, "engine.read")
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT r.id,r.revision,r.graph_id,v.name,(r.enabled AND r.version=g.latest),r.spec FROM engine_rules r
 JOIN engine_graphs g ON g.space_id=r.space_id AND g.id=r.graph_id
 JOIN engine_versions v ON v.space_id=r.space_id AND v.graph_id=r.graph_id AND v.version=r.version
 WHERE r.space_id=? AND r.source='CRON' ORDER BY r.enabled DESC,r.id`, a.Space)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var v api.Schedule
			var spec api.RuleSpec
			var raw []byte
			if err := rows.Scan(&v.ID, &v.Revision, &v.Parent, &v.Name, &v.Enabled, &raw); err != nil {
				return err
			}
			scope := contract.Scope(v.Parent)
			if !allow(scope) {
				continue
			}
			if err := json.Unmarshal(raw, &spec); err != nil {
				return err
			}
			v.Name += " · " + spec.Entry
			v.Cron, v.Zone = spec.Cron, spec.Zone
			v.Targets = []string{}
			// Rules() hides project references from readers without rule rights.
			// The live project-use guard also has to accept the calendar viewer.
			if p := spec.Project; p.Target != "" && s.Automation != nil && s.Demand(ctx, tx, "engine.rules", scope) == nil && s.Automation(ctx, tx, a, p) == nil {
				v.Targets = append(v.Targets, p.Target)
			}
			items = append(items, v)
			if len(items) > calendar.MaxSchedules {
				break
			}
		}
		return rows.Err()
	})
	if err != nil {
		return api.ScheduleWeek{}, err
	}
	return calendar.Expand(ctx, days, items)
}

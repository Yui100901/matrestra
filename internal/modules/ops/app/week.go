package app

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ops/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/calendar"
)

// Week uses the plan owner's current visibility over every server, exactly
// like List. No host operation, script, path or command leaves this method.
func (s *Service) Week(ctx context.Context, q api.WeekQuery) (api.ScheduleWeek, error) {
	days, err := calendar.Bounds(q)
	if err != nil {
		return api.ScheduleWeek{}, err
	}
	var items []api.Schedule
	anchors := map[string]int64{}
	err = s.Run(ctx, "ops.week", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		allow, err := s.ScopeFilter(ctx, tx, "ops.read")
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT v.definition,v.created_at FROM ops_plans p
 JOIN ops_plan_versions v ON v.space_id=p.space_id AND v.plan_id=p.id AND v.member=p.member AND v.revision=p.revision
 WHERE p.space_id=? AND p.member=? AND p.next_at>0 ORDER BY p.id`, a.Space, a.Member)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var raw []byte
			var anchor int64
			if err := rows.Scan(&raw, &anchor); err != nil {
				return err
			}
			var d api.OpsDefinition
			if err := json.Unmarshal(raw, &d); err != nil {
				return err
			}
			if d.Cron == "" || !visible(allow, d) {
				continue
			}
			items = append(items, api.Schedule{ID: d.ID, Revision: d.Revision, Name: d.Name, Targets: d.Nodes, Enabled: true, Cron: d.Cron, Zone: d.Zone})
			if domain.Once(d.Cron) || domain.Interval(d.Cron) {
				anchors[d.ID] = anchor
			}
			if len(items) > calendar.MaxSchedules {
				break
			}
		}
		return rows.Err()
	})
	if err != nil {
		return api.ScheduleWeek{}, err
	}
	if len(anchors) == 0 {
		return calendar.Expand(ctx, days, items)
	}
	return mixedWeek(ctx, days, items, anchors)
}

// Match calendar.Expand's ordering and occurrence budget. Compute elapsed
// intervals from the save, including across DST or a worker restart.
func mixedWeek(ctx context.Context, days []int64, items []api.Schedule, anchors map[string]int64) (api.ScheduleWeek, error) {
	out := api.ScheduleWeek{Days: days, Items: []api.Schedule{}, Limited: len(items) > calendar.MaxSchedules}
	remaining := 40000
	for _, v := range items[:min(len(items), calendar.MaxSchedules)] {
		if err := ctx.Err(); err != nil {
			return api.ScheduleWeek{}, err
		}
		if anchor, custom := anchors[v.ID]; custom {
			first, err := domain.NextStart(v.Cron, v.Zone, anchor, days[0]-1)
			if err != nil {
				return api.ScheduleWeek{}, access.ErrInvalid
			}
			if first == 0 || first >= days[7] {
				continue
			}
			second, err := domain.NextStart(v.Cron, v.Zone, anchor, first)
			if err != nil {
				return api.ScheduleWeek{}, access.ErrInvalid
			}
			for at := first; at < days[7] && len(v.Starts) <= remaining; at += second - first {
				v.Starts = append(v.Starts, at)
				if second == 0 {
					break
				}
			}
		} else {
			week, err := calendar.Expand(ctx, days, []api.Schedule{v})
			if err != nil {
				return api.ScheduleWeek{}, err
			}
			if len(week.Items) == 0 {
				continue
			}
			v = week.Items[0]
		}
		exceeded := len(v.Starts) > remaining
		if remaining > 0 {
			v.Starts = v.Starts[:min(len(v.Starts), remaining)]
			out.Items = append(out.Items, v)
			remaining -= len(v.Starts)
		}
		if exceeded {
			out.Limited = true
			break
		}
	}
	return out, nil
}

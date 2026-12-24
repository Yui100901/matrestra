package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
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
	err = s.Run(ctx, "ops.week", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		allow, err := s.ScopeFilter(ctx, tx, "ops.read")
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, "SELECT snapshot FROM ops_plans WHERE space_id=? AND member=? AND next_at>0 ORDER BY id", a.Space, a.Member)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			f, err := read[snapshot](rows)
			if err != nil {
				return err
			}
			d := f.Change.Definition
			if d.Cron == "" || !visible(allow, d) {
				continue
			}
			items = append(items, api.Schedule{ID: d.ID, Revision: d.Revision, Name: d.Name, Targets: d.Nodes, Enabled: true, Cron: d.Cron, Zone: d.Zone})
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

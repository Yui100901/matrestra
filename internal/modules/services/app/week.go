package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/services/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/calendar"
)

// Week returns quiet windows. URLs, probe outputs and guessed associations
// (e.g. a server sharing a hostname with a URL) never enter the calendar.
func (s *Service) Week(ctx context.Context, q api.WeekQuery) (api.ScheduleWeek, error) {
	days, err := calendar.Bounds(q)
	if err != nil {
		return api.ScheduleWeek{}, err
	}
	var items []api.Schedule
	err = s.LocalRead(ctx, "services.week", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		allow, err := s.ScopeFilter(ctx, tx, "services.read")
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, "SELECT policy FROM service_records WHERE space_id=? ORDER BY name,id", a.Space)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var v api.ServicePolicy
			var raw []byte
			if err := rows.Scan(&raw); err != nil {
				return err
			}
			if err := json.Unmarshal(raw, &v); err != nil {
				return err
			}
			if !allow(contract.Scope(v.ID)) || v.WindowEnd <= days[0] || v.WindowStart >= days[7] {
				continue
			}
			target := []string{v.ID}
			for _, addr := range v.Addresses {
				if addr.Source != "ssh" && addr.Source != "device" {
					continue
				}
				collector, ok := s.Optional[addr.Source]
				if !ok || collector.Revision == nil || s.Bus.Require(ctx, tx, addr.Source) != nil {
					continue
				}
				rev, err := collector.Revision(ctx, tx, a, addr.Target)
				if err == nil && rev == addr.SourceRevision && !slices.Contains(target, addr.Target) {
					target = append(target, addr.Target)
				}
			}
			items = append(items, api.Schedule{ID: v.ID, Name: v.Name, Revision: v.Revision, Targets: target, Starts: []int64{v.WindowStart}, End: v.WindowEnd, Enabled: true})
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

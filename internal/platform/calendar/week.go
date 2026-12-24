package calendar

import (
	"context"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

const MaxSchedules = 256
const maxStarts = 40000

// Bounds returns eight local day boundaries. Timestamps are absolute, not
// durations since midnight. A short or long Sunday is a normal calendar day.
func Bounds(q api.WeekQuery) ([]int64, error) {
	loc, err := location(q.Zone)
	if err != nil {
		return nil, access.ErrInvalid
	}
	at, err := time.ParseInLocation(time.DateOnly, q.Day, loc)
	if err != nil || at.Year() < 1971 || at.Year() > 9998 || at.Format(time.DateOnly) != q.Day {
		return nil, access.ErrInvalid
	}
	monday := at.AddDate(0, 0, -(int(at.Weekday())+6)%7)
	days := make([]int64, 8)
	for i := range days {
		days[i] = monday.AddDate(0, 0, i).UnixMilli()
	}
	return days, nil
}

// Expand runs after the authorized read transaction. Window end points are
// exclusive. A cron start has no implied duration or guaranteed execution.
func Expand(ctx context.Context, days []int64, items []api.Schedule) (api.ScheduleWeek, error) {
	out := api.ScheduleWeek{Days: days, Items: []api.Schedule{}, Limited: len(items) > MaxSchedules}
	remaining := maxStarts
	for _, v := range items[:min(MaxSchedules, len(items))] {
		if err := ctx.Err(); err != nil {
			return api.ScheduleWeek{}, err
		}
		if v.End > 0 {
			if len(v.Starts) == 1 && v.Starts[0] < days[7] && v.End > days[0] {
				out.Items = append(out.Items, v)
			}
			continue
		}
		schedule, zone, err := parse(v.Cron, v.Zone)
		if err != nil {
			return api.ScheduleWeek{}, access.ErrInvalid
		}
		start := time.UnixMilli(days[0]).In(zone).Add(-time.Millisecond)
		for {
			next := schedule.Next(start)
			if next.IsZero() || !next.After(start) || next.UnixMilli() >= days[7] {
				break
			}
			if remaining == 0 {
				out.Limited = true
				break
			}
			remaining--
			if remaining%256 == 0 && ctx.Err() != nil {
				return api.ScheduleWeek{}, ctx.Err()
			}
			v.Starts = append(v.Starts, next.UnixMilli())
			start = next
		}
		if len(v.Starts) > 0 {
			out.Items = append(out.Items, v)
		}
		if remaining == 0 && out.Limited {
			break
		}
	}
	return out, nil
}

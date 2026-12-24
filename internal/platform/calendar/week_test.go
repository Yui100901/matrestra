package calendar

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestWeekAcrossDST(t *testing.T) {
	for _, v := range []struct {
		day, cron string
		hours, n  int
	}{
		{"2025-03-09", "30 2 * * *", 167, 6}, // nonexistent 02:30
		{"2025-11-02", "30 1 * * *", 169, 8}, // 01:30 happens twice
		{"2025-07-17", "0 0 * * *", 168, 7},
	} {
		days, err := Bounds(api.WeekQuery{Day: v.day, Zone: "America/New_York"})
		if err != nil || days[7]-days[0] != int64(v.hours)*3600000 {
			t.Fatal(v, days, err)
		}
		week, err := Expand(t.Context(), days, []api.Schedule{{Cron: v.cron, Zone: "America/New_York", Enabled: true}})
		if err != nil || len(week.Items) != 1 || len(week.Items[0].Starts) != v.n {
			t.Fatal(v, week, err)
		}
		from := time.UnixMilli(days[0] - 1)
		for _, slot := range week.Items[0].Starts {
			next, err := NextTick(v.cron, "America/New_York", from)
			if err != nil || slot != next || slot < days[0] || slot >= days[7] {
				t.Fatal(v, slot, next, err)
			}
			from = time.UnixMilli(next)
		}
	}
}

func TestLocalMidnightTransitions(t *testing.T) {
	for _, v := range []struct {
		zone, date, first string
		index, hours      int
	}{
		{"America/Santiago", "2025-09-07", "2025-09-07T01:00:00-03:00", 6, 23},
		{"Africa/Cairo", "2025-04-25", "2025-04-25T01:00:00+03:00", 4, 23},
		{"America/Havana", "2024-11-03", "2024-11-03T00:00:00-04:00", 6, 25},
		{"Pacific/Apia", "2011-12-30", "2011-12-31T00:00:00+14:00", 4, 0},
	} {
		days, err := Bounds(api.WeekQuery{Day: v.date, Zone: v.zone})
		start, _ := time.Parse(time.RFC3339, v.first)
		if err != nil || days[v.index] != start.UnixMilli() ||
			days[v.index+1]-days[v.index] != int64(v.hours)*3600000 {
			t.Fatal(v, days, err)
		}
		if v.zone == "America/Santiago" {
			monday, err := Bounds(api.WeekQuery{Day: "2025-09-01", Zone: v.zone})
			if err != nil || !slices.Equal(monday, days) {
				t.Fatal("a week must not depend on which day is selected")
			}
		}
	}
}

func TestWeekBoundsWindowsAndLimits(t *testing.T) {
	for _, q := range []api.WeekQuery{{Day: "2026-02-30", Zone: "UTC"}, {Day: "2026-02-03", Zone: "Local"}, {Day: "2026-02-03", Zone: "not/a/zone"}} {
		if _, err := Bounds(q); !errors.Is(err, access.ErrInvalid) {
			t.Fatal(q, err)
		}
	}
	days, err := Bounds(api.WeekQuery{Day: "2026-12-24", Zone: "Asia/Shanghai"})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 12, 20, 16, 0, 0, 0, time.UTC).UnixMilli()
	if days[0] != start {
		t.Fatal("Monday", days)
	}
	week, err := Expand(t.Context(), days, []api.Schedule{
		{ID: "before", Starts: []int64{start - 1000}, End: start},
		{ID: "cross", Starts: []int64{start - 1}, End: days[1] + 1},
		{ID: "after", Starts: []int64{days[7]}, End: days[7] + 1},
		{ID: "daily", Cron: "0 16 * * *", Zone: "UTC"},
	})
	if err != nil || len(week.Items) != 2 || week.Items[0].ID != "cross" || !slices.Equal(week.Items[1].Starts, days[:7]) {
		t.Fatal(week, err)
	}
	week, err = Expand(t.Context(), days, slices.Repeat([]api.Schedule{{Cron: "* * * * *", Zone: "UTC"}}, 5))
	n := 0
	for _, item := range week.Items {
		n += len(item.Starts)
	}
	if err != nil || !week.Limited || n != maxStarts {
		t.Fatal(n, err)
	}
}

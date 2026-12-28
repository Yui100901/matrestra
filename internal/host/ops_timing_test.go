package host

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestOpsSchedulePreviewAndOneTime(t *testing.T) {
	r := operations(t)
	r.now = r.now.UTC().Truncate(time.Minute).Add(time.Minute)
	_, viewer, _ := r.operator(t, "schedule-viewer", "ops.read")
	in := api.OpsTiming{Zone: "UTC", Cron: "15 9 * * 1"}
	if _, err := r.svc.SchedulePreview(viewer, in); !errors.Is(err, access.ErrDenied) {
		t.Fatal("schedule preview without grant", err)
	}
	out, err := r.svc.SchedulePreview(r.actor, in)
	if err != nil || len(out.Starts) != 5 {
		t.Fatal("weekly preview", out, err)
	}
	for _, at := range out.Starts {
		v := time.UnixMilli(at).UTC()
		if v.Weekday() != time.Monday || v.Hour() != 9 || v.Minute() != 15 {
			t.Fatal("wrong weekday", v)
		}
	}
	due := r.now.Add(time.Minute)
	in.Cron = "@once " + due.Format("2006-01-02T15:04")
	out, err = r.svc.SchedulePreview(r.actor, in)
	if err != nil || !slices.Equal(out.Starts, []int64{due.UnixMilli()}) || len(r.calls) > 0 {
		t.Fatal("one-time preview", out, err)
	}
	d := sampleOps()
	d.Nodes, d.Batches = []string{"a"}, []int{1}
	d.Cron, d.Zone, d.Missed = in.Cron, in.Zone, "once"
	applyOps(t, r.svc, r.actor, api.OpsChange{Action: "save", Definition: d})
	week, err := r.svc.Week(r.actor, api.WeekQuery{Day: due.Format(time.DateOnly), Zone: "UTC"})
	if err != nil || len(week.Items) != 1 || !slices.Equal(week.Items[0].Starts, out.Starts) {
		t.Fatal("one-time calendar", week, err)
	}
	waiting := r.preview(t, api.OpsChange{Action: "save", Definition: d})
	r.worker.Cycle(t.Context())
	r.now = due
	if _, err := r.svc.SchedulePreview(r.actor, in); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("past date accepted", err)
	}
	if _, err := r.svc.Review(r.actor, api.OpsReview{ID: waiting.ID}); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("stale one-time preview accepted", err)
	}
	for range 5 {
		r.worker.Cycle(t.Context())
	}
	r.now = due.Add(5 * time.Minute)
	for range 3 {
		r.worker.Cycle(t.Context())
	}
	page, err := r.svc.List(r.actor)
	if err != nil || len(page.Plans) != 1 || page.Plans[0].NextAt != 0 || len(page.Ticks) != 1 || page.Ticks[0].Due != due.UnixMilli() ||
		len(page.Runs) != 1 || page.Runs[0].Status != "success" || !slices.Equal(r.calls, []string{"a"}) {
		t.Fatal("one-off dispatch", page, r.calls, err)
	}
}

func TestOpsIntervalSkipsBacklogAndRechecksTrust(t *testing.T) {
	r := operations(t)
	start := r.now
	d := sampleOps()
	d.Nodes, d.Batches = []string{"a"}, []int{1}
	d.Cron, d.Zone, d.Missed = "@every 37s", "Asia/Shanghai", "once"
	out, err := r.svc.SchedulePreview(r.actor, api.OpsTiming{Cron: d.Cron, Zone: d.Zone})
	if err != nil || len(out.Starts) != 5 || out.Starts[4] != start.Add(185*time.Second).UnixMilli() {
		t.Fatal("interval preview", out, err)
	}
	applyOps(t, r.svc, r.actor, api.OpsChange{Action: "save", Definition: d})
	week, err := r.svc.Week(r.actor, api.WeekQuery{Day: start.Add(37 * time.Second).UTC().Format(time.DateOnly), Zone: "UTC"})
	if err != nil || len(week.Items) != 1 || week.Items[0].Starts[0] != out.Starts[0] {
		t.Fatal("interval calendar", err)
	}
	r.worker.Cycle(t.Context())
	r.now = start.Add(95 * time.Second)
	for range 6 {
		r.worker.Cycle(t.Context())
	}
	page, err := r.svc.List(r.actor)
	if err != nil || len(page.Ticks) != 1 || page.Ticks[0].Status != "catchup" || len(page.Plans) != 1 ||
		page.Plans[0].NextAt != out.Starts[2] || len(page.Runs) != 1 || len(r.calls) != 1 {
		t.Fatal("interval replayed backlog or drifted", page, err)
	}
	r.version++
	r.now = start.Add(111 * time.Second)
	for range 4 {
		r.worker.Cycle(t.Context())
	}
	page, err = r.svc.List(r.actor)
	if err != nil || len(page.Ticks) != 2 || page.Ticks[0].Status != "blocked" || len(page.Runs) != 1 || len(r.calls) != 1 {
		t.Fatal("stale credential dispatched", page, err)
	}
}

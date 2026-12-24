package host

import (
	"context"
	"database/sql"
	"slices"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	index "github.com/Yui100901/matrestra/internal/modules/catalog/app"
	monitor "github.com/Yui100901/matrestra/internal/modules/services/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestWeekSharedMachineAndStaleBinding(t *testing.T) {
	h := operations(t)
	_, actor, _ := h.operator(t, "scheduler", "ops.read", "ops.schedule", "ops.command", "ssh.read", "ssh.use", "services.create", "services.read")
	d := sampleOps()
	d.Cron, d.Zone, d.Missed = "5 2 * * 3", "Asia/Shanghai", "skip"
	applyOps(t, h.svc, actor, api.OpsChange{Action: "save", Definition: d})
	revision := int64(2)
	s := monitor.Service{Runtime: h.runtime(), Index: index.Index, Optional: map[string]monitor.Collector{
		"ssh": {Revision: func(context.Context, *sql.Tx, access.Subject, string) (int64, error) { return revision, nil }},
	}}
	start := time.Date(2026, 12, 22, 18, 0, 0, 0, time.UTC)
	p := api.ServicePolicy{Name: d.Name, Owner: "东区", WindowStart: start.UnixMilli(), WindowEnd: start.Add(time.Hour).UnixMilli(),
		Addresses: []api.ServiceAddress{{Source: "ssh", Target: "a", Label: "机器甲", TimeoutMS: 1000}}, IntervalSeconds: 60, Failures: 2}
	ticket, err := s.Review(actor, api.ServiceReview{Policy: p, Proof: operatorProof()})
	if err != nil {
		t.Fatal(err)
	}
	saved, err := s.Apply(actor, api.ServiceApply{Policy: p, Token: ticket.Token})
	if err != nil {
		t.Fatal(err)
	}
	q := api.WeekQuery{Day: "2026-12-23", Zone: "Asia/Shanghai"}
	plans, err := h.svc.Week(actor, q)
	if err != nil || len(plans.Items) != 1 || len(plans.Items[0].Starts) != 1 || plans.Items[0].Starts[0] != start.Add(5*time.Minute).UnixMilli() {
		t.Fatal(plans, err)
	}
	windows, err := s.Week(actor, q)
	if err != nil || len(windows.Items) != 1 || !windows.Items[0].Enabled || !slices.Equal(windows.Items[0].Targets, []string{saved.ID, "a"}) {
		t.Fatal(windows, err)
	}
	revision++
	windows, err = s.Week(actor, q)
	if err != nil || len(windows.Items) != 1 || !slices.Equal(windows.Items[0].Targets, []string{saved.ID}) || len(h.calls) > 0 {
		t.Fatal("stale reference or side effect", windows, err)
	}
}

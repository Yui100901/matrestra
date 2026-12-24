package domain

import (
	"github.com/Yui100901/matrestra/api"
	"slices"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/robfig/cron/v3"
)

// NextTick handles IANA daylight transitions and advances from the present.
// Dates missed while the module is stopped do not accrue a backlog.
func NextTick(spec, zone string, after time.Time) (int64, error) {
	if zone == "" || zone == "Local" || len(zone) > 80 || len(spec) > 128 || len(strings.Fields(spec)) != 5 || strings.Contains(spec, "=") {
		return 0, ErrInput
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return 0, ErrInput
	}
	schedule, err := cron.ParseStandard(spec)
	if err != nil {
		return 0, ErrInput
	}
	next := schedule.Next(after.In(loc))
	if next.IsZero() || !next.After(after) {
		return 0, ErrInput
	}
	return next.UnixMilli(), nil
}

// Static inputs are checked when publishing. Channels carrying authenticated
// values can satisfy remaining required ports only at the actual dispatch.
func ValidateBinding(plan api.GraphPlan, r api.RuleSpec) error {
	for _, n := range plan.Draft.Nodes {
		if n.ID != r.Entry || n.Type != "engine.start" || !slices.Contains(n.Sources, r.Source) {
			continue
		}
		ports := slices.Clone(n.Parameters)
		if r.Source != "CRON" && r.Source != "UPSTREAM" && r.Source != "FLOW_CALL" {
			for i := range ports {
				ports[i].Required = false
			}
		}
		_, err := values(ports, r.Inputs, r.Source)
		return err
	}
	return ErrInput
}

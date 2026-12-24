package domain

import (
	"github.com/Yui100901/matrestra/api"
	"slices"

	"time"

	"github.com/Yui100901/matrestra/internal/platform/calendar"
)

func NextTick(spec, zone string, after time.Time) (int64, error) {
	n, err := calendar.NextTick(spec, zone, after)
	if err != nil {
		return 0, ErrInput
	}
	return n, nil
}

// Static inputs are checked when publishing. Channels carrying authenticated
// values can satisfy remaining required ports only at the actual dispatch.
func ValidateBinding(plan api.GraphPlan, r api.RuleSpec) error {
	for _, n := range plan.Draft.Nodes {
		if n.ID != r.Entry || n.Type != "engine.start" || !slices.Contains(n.Sources, r.Source) {
			continue
		}
		ports := slices.Clone(n.Parameters)
		for i := range ports {
			if ports[i].Setting != nil {
				ports[i].Required = false // supplied by the resolver, never by a rule
			}
		}
		if r.Source != "CRON" && r.Source != "UPSTREAM" && r.Source != "FLOW_CALL" {
			for i := range ports {
				ports[i].Required = false
			}
		}
		if b := r.Artifact; b != nil {
			p, ok := port(ports, b.Parameter)
			if r.Source != "UPSTREAM" || !ok || p.Kind != "artifact" {
				return ErrInput
			}
		}
		_, err := values(ports, TrialInputs(r), r.Source)
		return err
	}
	return ErrInput
}

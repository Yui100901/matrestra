package domain

import (
	"slices"
	"time"

	"github.com/Yui100901/matrestra/api"

	"github.com/Yui100901/matrestra/internal/platform/calendar"
)

func NextTick(spec, zone string, after time.Time) (int64, error) {
	n, err := calendar.NextTick(spec, zone, after)
	if err != nil {
		return 0, ErrInput
	}
	return n, nil
}

// MatchesUpstream accepts only settled results. The empty event is the
// original success-only rule. A pending receipt is not a failure.
func MatchesUpstream(event, status string) bool {
	switch status {
	case "success":
		return event == "" || event == "finished"
	case "failed", "partial", "timeout":
		return event == "failed" || event == "finished"
	case "cancelled":
		return event == "finished"
	}
	return false
}

// Static inputs are checked when publishing. Channels carrying authenticated
// values can satisfy remaining required ports only at the actual dispatch.
func ValidateBinding(plan api.GraphPlan, r api.RuleSpec) error {
	for _, n := range plan.Draft.Nodes {
		if n.ID != r.Entry || n.Type != "engine.start" || !slices.Contains(n.Sources, r.Source) {
			continue
		}
		ports := slices.Clone(n.Parameters)
		if r.Source == "UPSTREAM" && r.Event != "" {
			if (r.Event != "finished" && r.Event != "failed") || r.Artifact != nil || r.Artifacts != nil {
				return ErrInput
			}
			// Never let a failure or cancellation select a stale default or
			// literal artifact even when a successful run would produce one.
			for _, p := range ports {
				if p.Kind == "artifact" {
					return ErrInput
				}
			}
		}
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
		if r.Artifacts != nil && (r.Artifact != nil || len(r.Artifacts) == 0 || len(r.Artifacts) > len(ports)) {
			return ErrInput
		}
		for _, b := range ArtifactBindings(r) {
			p, ok := port(ports, b.Parameter)
			if r.Source != "UPSTREAM" || !ok || p.Kind != "artifact" || r.Artifacts != nil && p.Default != nil {
				return ErrInput
			}
		}
		_, err := values(ports, TrialInputs(r), r.Source)
		return err
	}
	return ErrInput
}

// ComputationOnly examines the reachable steps in a validated, pinned
// entry. A child call, a provider step or any new kind needs review even
// if an input might skip that branch on some runs.
func ComputationOnly(d api.GraphDraft, entry string) bool {
	nodes := make(map[string]api.GraphNode, len(d.Nodes))
	for _, n := range d.Nodes {
		nodes[n.ID] = n
	}
	if nodes[entry].Type != "engine.start" {
		return false
	}
	edges := make(map[string][]string)
	for _, e := range d.Edges {
		edges[e.From] = append(edges[e.From], e.To)
	}
	seen := map[string]bool{}
	todo := []string{entry}
	for len(todo) > 0 {
		id := todo[0]
		todo = todo[1:]
		if seen[id] {
			continue
		}
		seen[id] = true
		n := nodes[id]
		if n.Version != 1 {
			return false
		}
		switch n.Type {
		case "engine.start", "engine.end", "engine.parallel", "engine.join", "engine.branch", "engine.switch", "engine.wait", "engine.add", "engine.greater", "engine.concat":
		default:
			return false
		}
		todo = append(todo, edges[id]...)
	}
	return true
}

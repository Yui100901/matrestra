package app

import (
	"context"
	"database/sql"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

// PinnedPlan exposes only local computations to project operations.
// Device effects and child operations belong to the reviewed project
// bindings. External providers, credentials and arbitrary calls are excluded.
func (s *Service) PinnedPlan(ctx context.Context, tx *sql.Tx, a access.Subject, ref api.GraphRef) (api.GraphPlan, string, error) {
	var empty api.GraphPlan
	if err := s.Bus.Require(ctx, tx, "engine"); err != nil {
		return empty, "", err
	}
	if ref.ID == "" || ref.Version <= 0 {
		return empty, "", access.ErrInvalid
	}
	target := contract.Scope(ref.ID)
	stamp, err := s.GrantStamp(ctx, tx, a, access.ObjectCheck{Point: "engine.read", Target: target}, access.ObjectCheck{Point: "engine.run", Target: target}, access.ObjectCheck{Point: "engine.rules", Target: target})
	if err != nil {
		return empty, "", err
	}
	p, err := s.version(ctx, tx, a.Space, ref)
	if err != nil {
		return empty, "", err
	}
	if !p.Available {
		return empty, "", work.ErrUnavailable
	}
	if _, err := s.settings(ctx, tx, a, p.Plan.Draft, ""); err != nil {
		return empty, "", err
	}
	for _, v := range p.Plan.Draft.Nodes {
		if len(v.Environment) != 0 {
			return empty, "", access.ErrDenied
		}
		switch v.Type {
		case "engine.start", "engine.end", "engine.parallel", "engine.join", "engine.branch", "engine.switch", "engine.wait", "engine.add", "engine.greater", "engine.concat":
		default:
			return empty, "", access.ErrDenied
		}
		for _, ports := range [][]api.GraphPort{v.Parameters, v.Outputs} {
			for _, port := range ports {
				if !slices.Contains([]string{"text", "boolean", "integer", "number", "select"}, port.Kind) {
					return empty, "", access.ErrDenied
				}
			}
		}
	}
	return p.Plan, stamp, nil
}

func (s *Service) guardPinned(ctx context.Context, tx *sql.Tx, a access.Subject, b contract.Pinned) error {
	if s.CheckPinned == nil || b.Invocation == "" || b.Cause == "" || !slices.Contains([]string{"APP", "RESOURCE_EVENT", "API", "FLOW_CALL"}, b.Source) {
		return access.ErrDenied
	}
	if _, _, err := s.PinnedPlan(ctx, tx, a, b.Graph); err != nil {
		return err
	}
	return s.CheckPinned(ctx, tx, a, b)
}

// StartPinned is a separate internal entry. The ordinary manual, rule and
// webhook paths retain their latest-version fence.
func (s *Service) StartPinned(ctx context.Context, tx *sql.Tx, a access.Subject, b contract.Pinned, values []api.GraphValue) (api.GraphRun, error) {
	if err := s.guardPinned(ctx, tx, a, b); err != nil {
		return api.GraphRun{}, err
	}
	in := api.StartGraph{GraphRef: b.Graph, Entry: b.Entry, Inputs: values, Key: "operation:" + b.Invocation}
	return s.launch(ctx, tx, a, in, b.Source, b.Parent, b.Cause, b.Invocation)
}

func binding(x execution) contract.Pinned {
	return contract.Pinned{Invocation: x.State.Invocation, Cause: x.Cause, Parent: x.Parent, Entry: x.Entry, Source: x.Source, Graph: api.GraphRef{ID: x.GraphID, Version: x.Version}}
}

// PinnedStatus never returns intermediate graph values, input defaults or
// provider output. The project module checks readership for history.
func (s *Service) PinnedStatus(ctx context.Context, tx *sql.Tx, a access.Subject, b contract.Pinned, run string) (contract.PinnedResult, error) {
	var out contract.PinnedResult
	if b.Invocation == "" || run == "" {
		return out, access.ErrDenied
	}
	x, err := load(ctx, tx, a.Space, run)
	if err != nil {
		return out, err
	}
	if x.ActorRecord != a || binding(x) != b {
		return out, access.ErrDenied
	}
	out.Run = x.GraphRun
	if x.Status != "success" {
		return out, nil
	}
	p, err := s.version(ctx, tx, a.Space, b.Graph)
	if err != nil {
		return out, err
	}
	if _, err := s.settings(ctx, tx, a, p.Plan.Draft, b.Entry); err != nil {
		return contract.PinnedResult{}, err
	}
	for _, node := range p.Plan.Draft.Nodes {
		if node.Type != "engine.end" {
			continue
		}
		st := x.State.Step(node.ID)
		if st != nil && st.Status == "success" {
			out.Ends = append(out.Ends, contract.End{Node: node.ID, Values: st.Outputs})
		}
	}
	return out, nil
}

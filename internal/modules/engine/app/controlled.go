package app

import (
	"context"
	"database/sql"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// A reviewed human can start only a current, single MANUAL entry with
// server-side defaults. Deny waits, external steps, indirect calls, settings,
// credentials and unknown future operations. No draft is ever published.
func (s *Service) PreviewControlled(ctx context.Context, tx *sql.Tx, a access.Subject, t api.ControlTarget, execute bool) (api.ControlImpact, string, error) {
	var out api.ControlImpact
	if t.Tool != "run_execution_flow" || t.Option != "start" || t.Revision < 1 || s.Bus.Require(ctx, tx, "engine") != nil {
		return out, "", access.ErrDenied
	}
	if err := s.Background(ctx, tx, a, "engine.read", contract.Scope(t.ID)); err != nil {
		return out, "", err
	}
	if execute {
		if err := s.Background(ctx, tx, a, "engine.run", contract.Scope(t.ID)); err != nil {
			return out, "", err
		}
	}
	d, err := draft(ctx, tx, a.Space, t.ID)
	if err != nil {
		return out, "", err
	}
	if d.Revision != t.Revision || d.Latest < 1 || !manualEntry(d.Draft) {
		return out, "", access.ErrConflict
	}
	p, err := s.activePlan(ctx, tx, a.Space, api.GraphRef{ID: t.ID, Version: d.Latest})
	if err != nil {
		return out, "", err
	}
	if !manualEntry(p.Draft) {
		return out, "", access.ErrDenied
	}
	for _, n := range p.Draft.Nodes {
		switch n.Type {
		case "engine.start", "engine.end", "engine.add", "engine.greater", "engine.concat", "engine.branch", "engine.parallel", "engine.join", "engine.switch":
		default:
			return out, "", access.ErrDenied
		}
		for _, ports := range [][]api.GraphPort{n.Parameters, n.Outputs} {
			for _, port := range ports {
				if port.Setting != nil || !slices.Contains([]string{"number", "integer", "boolean", "text", "select"}, port.Kind) {
					return out, "", access.ErrDenied
				}
			}
		}
	}
	if _, err := s.entryValues(ctx, tx, a, p, t.Option, "MANUAL", nil); err != nil {
		return out, "", err
	}
	return api.ControlImpact{Name: d.Name, Published: d.Latest, Steps: len(p.Draft.Nodes)}, p.Digest, nil
}

func (s *Service) StartControlled(ctx context.Context, tx *sql.Tx, a access.Subject, t api.ControlTarget, operation string) (string, error) {
	if operation == "" {
		return "", access.ErrInvalid
	}
	v, _, err := s.PreviewControlled(ctx, tx, a, t, true)
	if err != nil {
		return "", err
	}
	key := "assistant:" + operation
	// A private invocation identity prevents successful local arithmetic
	// from fanning out through unrelated UPSTREAM rules.
	r, err := s.launch(ctx, tx, a, api.StartGraph{GraphRef: api.GraphRef{ID: t.ID, Version: v.Published}, Entry: t.Option, Key: key}, "MANUAL", "", operation, key)
	if err != nil {
		return "", err
	}
	if r.Status == "running" || r.Status == "review" {
		return "", access.ErrConflict
	}
	err = s.logTrigger(ctx, tx, a.Space, t.ID, "", api.RuleLog{Entry: t.Option, Source: "MANUAL", Actor: a.Member, RunID: r.ID, Reason: "started"})
	return r.ID, err
}

func (s *Service) ControlledStatus(ctx context.Context, tx *sql.Tx, a access.Subject, t api.ControlTarget, operation, run string) (string, error) {
	if err := s.Bus.Require(ctx, tx, "engine"); err != nil {
		return "", err
	}
	x, err := load(ctx, tx, a.Space, run)
	if err != nil {
		return "", err
	}
	if operation == "" || x.ActorRecord != a || x.GraphID != t.ID || x.Entry != t.Option || x.Cause != operation || x.State.Invocation != "assistant:"+operation {
		return "", access.ErrDenied
	}
	return x.Status, nil
}

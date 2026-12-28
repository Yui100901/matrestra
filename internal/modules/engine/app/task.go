package app

import (
	"context"
	"database/sql"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/modules/engine/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func snapshot(j work.Job, x *execution, plan api.GraphPlan, d domain.Dispatch) (contract.Task, error) {
	entry := x.State.Step(x.Entry)
	if entry == nil || entry.Status != "success" || domain.ValueDigest(entry.Outputs) != x.InputDigest {
		return contract.Task{}, work.ErrLease
	}
	for _, n := range plan.Draft.Nodes {
		if n.ID == x.Entry && n.Type == "engine.start" {
			if x.State.RetryOf != nil && (x.Source != retrySource || d.Node.Type != "delivery.deploy" || d.Node.Version != 1) {
				return contract.Task{}, work.ErrLease
			}
			return contract.Task{Job: j, Actor: x.ActorRecord, Run: x.GraphRun, Step: d.Node.ID, Iteration: d.Iteration,
				BuildArgs: slices.Clone(d.Node.BuildArgs), RetryOf: x.State.RetryOf,
				RetryExit75: d.Node.RetryExit75, Uses: outputUses(plan.Draft, d.Node.ID), Ports: n.Parameters, Environment: slices.Clone(n.Environment), Parameters: slices.Clone(entry.Outputs), Inputs: slices.Clone(d.Inputs)}, nil
		}
	}
	return contract.Task{}, work.ErrLease
}

// GuardTask is for providers making their last check immediately before a
// remote effect. A lookup attempt must never re-enter this write path.
func (s *Service) GuardTask(ctx context.Context, tx *sql.Tx, t contract.Task) error {
	j := t.Job
	if err := s.Bus.CheckLease(ctx, tx, j); err != nil {
		return err
	}
	x, err := load(ctx, tx, j.Space, j.Target)
	if err != nil {
		return err
	}
	if x.Status != "running" || x.ActorRecord != t.Actor || x.ID != t.Run.ID || x.GraphID != t.Run.GraphID || x.Version != t.Run.Version || x.Cause != j.Cause || x.InputDigest != domain.ValueDigest(t.Parameters) {
		return work.ErrLease
	}
	if x.Source != t.Run.Source || (t.RetryOf == nil) != (x.State.RetryOf == nil) || t.RetryOf != nil && *t.RetryOf != *x.State.RetryOf {
		return work.ErrLease
	}
	var digest string
	err = tx.QueryRowContext(ctx, `SELECT input_digest FROM engine_attempts WHERE space_id=? AND run_id=? AND job=? AND generation=? AND node=? AND iteration=? AND status='running'`, j.Space, j.Target, j.ID, j.Generation, t.Step, t.Iteration).Scan(&digest)
	if err == sql.ErrNoRows || err == nil && digest != domain.ValueDigest(t.Inputs) {
		return work.ErrLease
	}
	if err != nil {
		return err
	}
	plan, err := s.activePlan(ctx, tx, j.Space, api.GraphRef{ID: x.GraphID, Version: x.Version})
	if err != nil {
		return err
	}
	if err := s.Background(ctx, tx, x.ActorRecord, "engine.run", contract.Scope(x.GraphID)); err != nil {
		return err
	}
	if !slices.ContainsFunc(plan.Draft.Nodes, func(n api.GraphNode) bool { return n.ID == t.Step && slices.Equal(n.BuildArgs, t.BuildArgs) }) {
		return work.ErrLease
	}
	for _, n := range plan.Draft.Nodes {
		if n.ID == x.Entry {
			if !slices.Equal(n.Environment, t.Environment) {
				return work.ErrLease
			}
			return s.guardRule(ctx, tx, x, plan)
		}
	}
	return work.ErrLease
}

// Install is only called by the host during assembly, before handlers or
// workers can run. Reject duplicates atomically, preserving prior providers.
func (s *Service) Install(providers ...Provider) error {
	var specs []api.StepSpec
	for _, v := range s.registry.Catalog() {
		if v.Provider != "engine" {
			specs = append(specs, v)
		}
	}
	for _, p := range providers {
		_, local := p.Handler.(localAdapter)
		_, external := p.Handler.(externalAdapter)
		if local == external || local && p.Spec.Recovery != "recompute" {
			return access.ErrInvalid
		}
		specs = append(specs, p.Spec)
	}
	r, err := domain.NewRegistry(specs...)
	if err != nil {
		return err
	}
	if s.handlers == nil {
		s.handlers = make(map[versionKey]Adapter)
	}
	for _, p := range providers {
		s.handlers[versionKey{p.Spec.Type, p.Spec.Version}] = p.Handler
	}
	s.registry = r
	return nil
}

type outputChecker interface {
	CheckOutputs(context.Context, *sql.Tx, access.Subject, api.GraphNode, []contract.OutputUse) []api.GraphIssue
}

func outputUses(d api.GraphDraft, id string) []contract.OutputUse {
	var uses []contract.OutputUse
	for _, n := range d.Nodes {
		for _, in := range n.Inputs {
			if in.Value != nil || in.From != id {
				continue
			}
			optional := n.Type == "engine.end" && slices.ContainsFunc(n.Outputs, func(p api.GraphPort) bool { return p.Name == in.Name && !p.Required })
			uses = append(uses, contract.OutputUse{Node: n.ID, Input: in.Name, Port: in.Port, Optional: optional})
		}
	}
	return uses
}

// Validate provider-specific limits before preview or publication. Enabling
// a module later must never turn a dynamic binding into a fixed authority.
func (s *Service) compile(ctx context.Context, tx *sql.Tx, a access.Subject, r *domain.Registry, d api.GraphDraft) (api.GraphPlan, []api.GraphIssue) {
	plan, issues := r.Compile(d)
	for _, n := range plan.Draft.Nodes {
		handler := s.handlers[versionKey{n.Type, n.Version}]
		if checker, ok := handler.(outputChecker); ok {
			issues = append(issues, checker.CheckOutputs(ctx, tx, a, n, outputUses(plan.Draft, n.ID))...)
		}
		if local, ok := handler.(localAdapter); ok {
			if reason := local.Validate(n); reason != "" {
				issues = append(issues, api.GraphIssue{Node: n.ID, Field: "inputs", Reason: reason})
			}
		}
	}
	if len(issues) > 0 {
		return api.GraphPlan{}, issues
	}
	return plan, issues
}

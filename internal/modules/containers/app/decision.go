package app

import (
	"context"
	"database/sql"
	"slices"

	"github.com/Yui100901/matrestra/api"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

type transition struct {
	Before    operation
	Change    api.ContainerDecision
	Actor     access.Subject
	Approval  string
	Inspector binding
}

func (d transition) direct() bool {
	return d.Change.Action == "request" || d.Change.Action == "inspect"
}

// A production approval authorizes another member to execute. Captures
// can stop a service and export application data even on a test host.
func (d transition) requiresProof() bool {
	return d.Change.Action == "approve" || d.Change.Action == "execute" &&
		(d.Before.Host.Stage != "test" || d.Before.Kind != "restore" && !control(d.Before.Kind) && !directImage(d.Before.Kind))
}

// Both actors' current grant sources, the exact machine and the policy
// snapshot must survive until the last remote effect.
func (s *Service) authorized(ctx context.Context, tx *sql.Tx, o operation, execute bool) (Policy, error) {
	if o.ExpiresAt <= s.Bus.Now().UnixMilli() {
		return Policy{}, access.ErrConflict
	}
	p, err := s.recheck(ctx, tx, o.Binding)
	if err != nil {
		return Policy{}, err
	}
	if execute && o.Host.Stage == "production" {
		stamp, err := s.approver(ctx, tx, o.Binding, o.Reviewer)
		if err != nil || stamp == "" || stamp != o.Approval || o.Approver != o.Reviewer.Member {
			return Policy{}, access.ErrDenied
		}
	}
	return p, nil
}

func (s *Service) decision(ctx context.Context, tx *sql.Tx, a access.Subject, in api.ContainerDecision) (transition, error) {
	var d transition
	if _, err := s.read(ctx, tx, a, in.ProjectID); err != nil {
		return d, err
	}
	o, err := load(ctx, tx, a.Space, in.ID)
	if err != nil || o.ContainerRef != in.ContainerRef {
		return d, access.ErrConflict
	}
	if !slices.Contains(s.display(ctx, tx, a, o).Actions, in.Action) {
		return d, access.ErrDenied
	}
	comment := in.Action == "approve" || in.Action == "reject" || in.Action == "abandon"
	if comment && !explanation(in.Comment) || !comment && in.Comment != "" {
		return d, access.ErrInvalid
	}
	d = transition{Before: o, Change: in, Actor: a}
	switch in.Action {
	case "abandon", "inspect":
		if err = owns(ctx, tx, o); err != nil {
			return d, err
		}
		if err = s.Demand(ctx, tx, "delivery.reconcile", projects.Scope(o.ProjectID)); err != nil {
			return d, err
		}
		if in.Action == "inspect" {
			d.Inspector, _, err = s.bind(ctx, tx, a, o.Host.ContainerTarget, "containers.read", api.GraphRef{}, false)
			if err != nil || d.Inspector.Host != o.Host || d.Inspector.Policy != o.Binding.Policy {
				return d, access.ErrConflict
			}
		}
		return d, nil
	case "approve", "reject":
		d.Approval, err = s.approver(ctx, tx, o.Binding, a)
		if err != nil || in.Action == "reject" {
			return d, err
		}
	case "withdraw":
		return d, nil
	case "request", "execute":
		if a != o.Binding.Actor {
			return d, access.ErrDenied
		}
	default:
		return d, access.ErrInvalid
	}
	_, err = s.authorized(ctx, tx, o, in.Action == "execute")
	if err == nil && in.Action == "execute" {
		// Surface a known lock before requesting credentials. reserve still
		// arbitrates concurrent plans atomically at the point of dispatch.
		var busy bool
		err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM containers_locks WHERE engine=?)", o.Host.Engine).Scan(&busy)
		if err == nil && busy {
			return d, access.ErrConflict
		}
	}
	return d, err
}

func (s *Service) PreviewDecision(ctx context.Context, in api.ContainerDecision) (api.ContainerImpact, error) {
	var out api.ContainerImpact
	err := s.Run(ctx, "containers.decision_preview", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		d, err := s.decision(ctx, tx, a, in)
		if err != nil {
			return err
		}
		out.RequiresProof = d.requiresProof()
		// A reviewer may see the applicant but has no implicit SSH grant.
		if in.Action == "execute" {
			out.User = d.Before.Binding.Machine.Binding.User
		}
		return nil
	})
	return out, err
}

func (s *Service) Review(ctx context.Context, in api.ContainerReview) (api.Ticket, error) {
	impact, err := s.PreviewDecision(ctx, in.Change)
	if err != nil {
		return api.Ticket{}, err
	}
	inspect := func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		d, err := s.decision(ctx, tx, a, in.Change)
		if err == nil && d.requiresProof() != impact.RequiresProof {
			return nil, access.ErrConflict
		}
		return d, err
	}
	if impact.RequiresProof {
		return s.Confirm(ctx, in.Proof, "containers.decision", "", inspect)
	}
	return s.Acknowledge(ctx, "containers.decision", "", inspect)
}

func (s *Service) Apply(ctx context.Context, in api.ContainerApply) (api.ContainerOperation, error) {
	var out api.ContainerOperation
	err := s.Run(ctx, "containers.decision", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		d, err := s.decision(ctx, tx, a, in.Change)
		if err != nil {
			return err
		}
		if d.requiresProof() {
			err = s.Consume(ctx, tx, in.Token, "containers.decision", d)
		} else if !d.direct() || in.Token != "" {
			err = s.ConsumeImpact(ctx, tx, in.Token, "containers.decision", d)
		}
		if err != nil {
			return err
		}
		o := d.Before
		switch in.Change.Action {
		case "request":
			o.State = "pending"
		case "withdraw":
			o.State = "withdrawn"
		case "reject", "approve":
			o.Approver, o.Comment, o.Reviewer, o.Approval = a.Member, in.Change.Comment, a, d.Approval
			o.State = "approved"
			if in.Change.Action == "reject" {
				o.State = "rejected"
			}
		case "abandon":
			if err = release(ctx, tx, o); err != nil {
				return err
			}
			o.State, o.Outcome = "abandoned", in.Change.Comment
			o.FinishedAt = s.Bus.Now().UnixMilli()
		case "execute", "inspect":
			if in.Change.Action == "execute" {
				if err = reserve(ctx, tx, o); err != nil {
					return err
				}
				o.State = "queued"
			} else {
				o.State = "inspecting"
				o.Inspector = d.Inspector
			}
			o.Job, err = s.Bus.Enqueue(ctx, tx, a.Trace(o.ID), work.Spec{Module: "containers", Kind: "transfer", Recovery: work.Retry}, s.Bus.Now())
			if err != nil {
				return err
			}
		default:
			return access.ErrInvalid
		}
		if err = s.save(ctx, tx, a, &o); err != nil {
			return err
		}
		out = s.display(ctx, tx, a, o)
		return nil
	})
	if err != nil {
		return api.ContainerOperation{}, err
	}
	return out, nil
}

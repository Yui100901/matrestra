package app

import (
	"context"
	"database/sql"
	"slices"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

type transition struct {
	Before    operation
	Change    api.ContainerDecision
	Actor     access.Subject
	Inspector binding
}

func (d transition) direct() bool {
	return d.Change.Action == "inspect"
}

// Production changes require fresh proof. Captures
// can stop a service and export application data even on a test host.
func (d transition) requiresProof() bool {
	if d.Before.transferKind() {
		return false // Only test engines or credential-bound project registries qualify.
	}
	return d.Change.Action == "execute" &&
		(d.Before.Host.Stage != "test" || d.Before.Kind != "restore" && d.Before.Kind != "archive" && !retentionKind(d.Before.Kind) && !control(d.Before.Kind) && !directImage(d.Before.Kind))
}

// Current grant sources, the exact machine and the policy
// snapshot must survive until the last remote effect.
func (s *Service) authorized(ctx context.Context, tx *sql.Tx, o operation) (Policy, error) {
	if err := s.checkStandalone(ctx, tx, o); err != nil {
		return Policy{}, err
	}
	if err := s.checkLocation(ctx, tx, o); err != nil {
		return Policy{}, err
	}
	if o.ExpiresAt <= s.Bus.Now().UnixMilli() {
		return Policy{}, access.ErrConflict
	}
	if err := protection(ctx, tx, &o, false); err != nil {
		return Policy{}, err
	}
	if o.transferKind() {
		_, p, err := s.checkTransfer(ctx, tx, o)
		return p, err
	}
	p, err := s.recheck(ctx, tx, o.Binding)
	if err != nil {
		return Policy{}, err
	}
	return p, nil
}

func (s *Service) decision(ctx context.Context, tx *sql.Tx, a access.Subject, in api.ContainerDecision) (transition, error) {
	var d transition
	o, err := load(ctx, tx, a.Space, in.ID)
	if err != nil || o.ContainerRef != in.ContainerRef {
		return d, access.ErrConflict
	}
	if in.ProjectID != "" {
		_, err = s.read(ctx, tx, a, in.ProjectID)
	} else if id, ok := strings.CutPrefix(o.Host.TargetID, serverPrefix); ok {
		err = s.serverRead(ctx, tx, a, id)
	} else {
		return d, access.ErrDenied
	}
	if err != nil {
		return d, err
	}
	if !slices.Contains(s.display(ctx, tx, a, o).Actions, in.Action) {
		return d, access.ErrDenied
	}
	comment := in.Action == "abandon"
	if comment && !explanation(in.Comment) || !comment && in.Comment != "" {
		return d, access.ErrInvalid
	}
	d = transition{Before: o, Change: in, Actor: a}
	switch in.Action {
	case "abandon", "inspect":
		if err = owns(ctx, tx, o); err != nil {
			return d, err
		}
		if err = s.reconcile(ctx, tx, o.Host); err != nil {
			return d, err
		}
		if in.Action == "inspect" {
			d.Inspector, _, err = s.bind(ctx, tx, a, o.Host.ContainerTarget, "containers.read", api.GraphRef{}, false)
			if err != nil || d.Inspector.Host != o.Host || d.Inspector.Policy != o.Binding.Policy {
				return d, access.ErrConflict
			}
		}
		return d, nil
	case "execute":
		if a != o.Binding.Actor {
			return d, access.ErrDenied
		}
	default:
		return d, access.ErrInvalid
	}
	_, err = s.authorized(ctx, tx, o)
	if err == nil && in.Action == "execute" {
		// Surface a known lock before requesting credentials. reserve still
		// arbitrates concurrent plans atomically at the point of dispatch.
		var busy bool
		err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM containers_locks WHERE engine=?)", o.lockKey()).Scan(&busy)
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
		case "abandon":
			if err = release(ctx, tx, o); err != nil {
				return err
			}
			o.State, o.Outcome = "abandoned", in.Change.Comment
			o.FinishedAt = s.Bus.Now().UnixMilli()
		case "execute", "inspect":
			if retentionKind(o.Kind) && in.Change.Action == "execute" {
				if err = saveProtection(ctx, tx, o); err != nil {
					return err
				}
				o.State, o.Outcome, o.FinishedAt = "success", "verified", s.Bus.Now().UnixMilli()
				break
			}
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

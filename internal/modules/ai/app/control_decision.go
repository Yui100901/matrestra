package app

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func controlPermission(action string) string {
	switch action {
	case "approve", "reject":
		return review
	case "execute", "withdraw":
		return request
	}
	return ""
}

type controlProof struct {
	Decision  api.AssistantDecision
	Actor     access.Subject
	Evidence  controlEvidence
	Stamp     string
	ExpiresAt int64
}

func (s *Service) independent(ctx context.Context, tx *sql.Tx, a access.Subject, e controlEvidence) (string, error) {
	if !separate(a, e.Owner) || !separate(a, e.Manager) {
		return "", access.ErrDenied
	}
	return s.controlStamp(ctx, tx, a, e.Policy.Target, review)
}

func (s *Service) inspectControl(ctx context.Context, tx *sql.Tx, a access.Subject, r controlRecord, d api.AssistantDecision) (controlProof, error) {
	e := r.evidence
	proof := controlProof{Decision: d, Actor: a, Evidence: e, ExpiresAt: r.ExpiresAt}
	if r.ID != d.ID || r.Revision != d.Revision || r.RunID != "" || (r.State != "pending" && r.State != "approved") || r.ExpiresAt <= s.Bus.Now().UnixMilli() {
		return proof, access.ErrConflict
	}
	var err error
	switch d.Action {
	case "approve", "reject":
		if !r.CanReview {
			return proof, access.ErrDenied
		}
		proof.Stamp, err = s.independent(ctx, tx, a, e)
		if err != nil || d.Action == "reject" {
			return proof, err
		}
	case "withdraw":
		if !r.Own {
			return proof, access.ErrDenied
		}
		checks := append(objectChecks(e.Policy.Target, false), access.ObjectCheck{Point: "ai.use"}, access.ObjectCheck{Point: request})
		proof.Stamp, err = s.GrantStamp(ctx, tx, a, checks...)
		return proof, err
	case "execute":
		if !r.Own || r.State != "approved" {
			return proof, access.ErrDenied
		}
		session, err := s.controlSession(ctx, tx, r.Policy.Target)
		if err != nil || session != e.Session {
			return proof, access.ErrDenied
		}
		proof.Stamp, err = s.independent(ctx, tx, e.Reviewer, e)
		if err != nil || proof.Stamp != e.Approval {
			return proof, access.ErrDenied
		}
	default:
		return proof, access.ErrInvalid
	}
	live, err := s.controlBasis(ctx, tx, e.Owner, r.Policy)
	if err != nil {
		return proof, err
	}
	if live.Basis != e.Basis || live.Impact != e.Impact || live.Manager != e.Manager {
		return proof, access.ErrConflict
	}
	return proof, nil
}

// Approval opens a restricted execution path. Only dispatch through the
// server's SSH identity needs another proof at execution time. Flow runs
// are limited by the provider to local computation without downstream work.
func (p controlProof) requiresProof() bool {
	return p.Decision.Action == "approve" || p.Decision.Action == "execute" && p.Evidence.Policy.Target.Tool != runFlow
}

func (s *Service) controlImpact(ctx context.Context, tx *sql.Tx, a access.Subject, d api.AssistantDecision) (api.ControlDecisionImpact, controlProof, error) {
	r, err := s.visibleControl(ctx, tx, a, d.ID)
	if err != nil {
		return api.ControlDecisionImpact{}, controlProof{}, err
	}
	proof, err := s.inspectControl(ctx, tx, a, r, d)
	if err != nil {
		return api.ControlDecisionImpact{}, controlProof{}, err
	}
	if r.CanReview {
		// Keep the same action flags as the history. Lost execution rights
		// may prevent approval while an independent rejection remains valid.
		r.CanApprove = d.Action == "approve"
		if d.Action == "reject" {
			d.Action = "approve"
			_, err := s.inspectControl(ctx, tx, a, r, d)
			r.CanApprove = err == nil
		}
	}
	return api.ControlDecisionImpact{Record: r.ControlRecord, RequiresProof: proof.requiresProof()}, proof, nil
}

func (s *Service) ControlDecisionPreview(ctx context.Context, d api.AssistantDecision) (api.ControlDecisionImpact, error) {
	point := controlPermission(d.Action)
	if point == "" {
		return api.ControlDecisionImpact{}, access.ErrInvalid
	}
	var plan api.ControlDecisionImpact
	err := s.Run(ctx, "ai.control.preview", point, func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		plan, _, err = s.controlImpact(ctx, tx, a, d)
		return err
	})
	if err != nil {
		return api.ControlDecisionImpact{}, err
	}
	return plan, nil
}

func (s *Service) ControlDecisionReview(ctx context.Context, in api.AssistantDecisionReview) (api.Ticket, error) {
	d := in.Decision
	plan, err := s.ControlDecisionPreview(ctx, d)
	if err != nil {
		return api.Ticket{}, err
	}
	action, point := "ai.control."+d.Action, controlPermission(d.Action)
	inspect := func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		current, proof, err := s.controlImpact(ctx, tx, a, d)
		if err != nil {
			return nil, err
		}
		if plan != current {
			return nil, access.ErrConflict
		}
		return proof, nil
	}
	if plan.RequiresProof {
		return s.Confirm(ctx, in.Proof, action, point, inspect)
	}
	return s.Acknowledge(ctx, action, point, inspect)
}

// Only a local operation or a formal ops queue admission is allowed inside
// this transaction. A network send cannot be retried from a proposal.
func (s *Service) ControlDecisionApply(ctx context.Context, in api.AssistantDecisionApply) (api.ControlRecord, error) {
	d := in.Decision
	point := controlPermission(d.Action)
	if point == "" {
		return api.ControlRecord{}, access.ErrInvalid
	}
	var out api.ControlRecord
	action := "ai.control." + d.Action
	err := s.Run(ctx, action, point, func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		r, err := s.visibleControl(ctx, tx, a, d.ID)
		if err != nil {
			return err
		}
		if d.Action == "execute" && r.Own && r.State == "admitted" {
			out = r.ControlRecord
			return nil
		}
		proof, err := s.inspectControl(ctx, tx, a, r, d)
		if err != nil {
			return err
		}
		if proof.requiresProof() {
			err = s.Consume(ctx, tx, in.Token, action, proof)
		} else {
			err = s.ConsumeImpact(ctx, tx, in.Token, action, proof)
		}
		if err != nil {
			return err
		}
		state := ""
		switch d.Action {
		case "approve":
			state = "approved"
			r.evidence.Reviewer, r.evidence.Approval = a, proof.Stamp
		case "reject":
			state = "rejected"
			r.evidence.Reviewer = a
		case "withdraw":
			state = "revoked"
		case "execute":
			provider, err := s.provider(ctx, tx, r.Policy.Target.Tool)
			if err != nil {
				return err
			}
			r.RunID, err = provider.StartControlled(ctx, tx, a, r.Policy.Target, r.ID)
			if err != nil {
				return err
			}
			if r.RunID == "" {
				return access.ErrConflict
			}
			r.Result, err = provider.ControlledStatus(ctx, tx, a, r.Policy.Target, r.ID, r.RunID)
			if err != nil {
				return err
			}
			state = "admitted"
		}
		raw, err := json.Marshal(r.evidence)
		if err != nil {
			return err
		}
		now := s.Bus.Now().UnixMilli()
		v, err := tx.ExecContext(ctx, `UPDATE ai_controls SET state=?,revision=revision+1,snapshot=?,updated_at=?,run_id=?,result=?
 WHERE space_id=? AND id=? AND revision=? AND state=? AND expires_at>? AND run_id=''`, state, raw, now, r.RunID, r.Result, a.Space, r.ID, d.Revision, r.State, now)
		if err != nil {
			return err
		}
		if n, err := v.RowsAffected(); err != nil || n != 1 {
			return access.ErrConflict
		}
		if err = s.auditControl(ctx, tx, a, r.Policy, r.ID, state); err != nil {
			return err
		}
		r, err = s.visibleControl(ctx, tx, a, d.ID)
		out = r.ControlRecord
		return err
	})
	if err != nil {
		return api.ControlRecord{}, err
	}
	return out, nil
}

// Lookup by the immutable proposal ID only. Callers cannot supply an
// outcome, a different business run, a second command or an alternate actor.
func (s *Service) ControlReceipt(ctx context.Context, in api.ControlRef) (api.ControlRecord, error) {
	var out api.ControlRecord
	err := s.Run(ctx, "ai.control.reconcile", "ai.use", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		r, err := s.visibleControl(ctx, tx, a, in.ID)
		if err != nil {
			return err
		}
		out = r.ControlRecord
		if r.State != "admitted" || r.RunID == "" {
			return nil
		}
		provider, err := s.provider(ctx, tx, r.Policy.Target.Tool)
		if err != nil {
			return err
		}
		status, err := provider.ControlledStatus(ctx, tx, r.evidence.Owner, r.Policy.Target, r.ID, r.RunID)
		if err != nil {
			return err
		}
		if status == r.Result {
			return nil
		}
		now := s.Bus.Now().UnixMilli()
		_, err = tx.ExecContext(ctx, `UPDATE ai_controls SET revision=revision+1,updated_at=?,result=? WHERE space_id=? AND id=? AND run_id=? AND state='admitted'`, now, status, a.Space, r.ID, r.RunID)
		if err != nil {
			return err
		}
		out.Result, out.UpdatedAt, out.Revision = status, now, r.Revision+1
		return s.auditControl(ctx, tx, a, r.Policy, r.ID, "reconciled")
	})
	if err != nil {
		return api.ControlRecord{}, err
	}
	return out, nil
}

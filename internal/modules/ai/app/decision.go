package app

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/Yui100901/matrestra/api"
	graph "github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func decisionPermission(action string) string {
	switch action {
	case "approve", "reject":
		return "ai.approve"
	case "execute", "withdraw":
		return "ai.propose"
	}
	return ""
}

type decisionProof struct {
	Decision                  api.AssistantDecision
	Actor, Owner, Reviewer    access.Subject
	Target                    api.GraphSummary
	Snapshot, Stamp, Approval string
	PolicyEditor              string
	Tool                      api.AssistantTool
	ExpiresAt, PolicyRevision int64
}

func (s *Service) reviewerStamp(ctx context.Context, tx *sql.Tx, p *proposal, a access.Subject) (string, error) {
	if a.Space != p.owner.Space || a.Member == p.owner.Member || a.Principal == p.owner.Principal || a.Person == p.owner.Person {
		return "", access.ErrDenied
	}
	// Apply the task list's separation rule to direct decisions and to
	// approvals recorded before an upgrade. Only the current policy editor
	// is retained, so a different revision cannot establish independence.
	if !nonce.MatchString(p.policyEditor) || p.policyEditor == a.Member {
		return "", access.ErrDenied
	}
	if err := s.BackgroundSpace(ctx, tx, a, "ai.approve"); err != nil {
		return "", err
	}
	return s.GrantStamp(ctx, tx, a, access.ObjectCheck{Point: "ai.use"}, access.ObjectCheck{Point: "ai.approve"}, access.ObjectCheck{Point: "engine.read", Target: graph.Scope(p.Target.ID)})
}

// A preview is not an authority. Rebuild the same typed decision before
// consuming the ticket, in the transaction that will apply the command.
func (s *Service) inspectDecision(ctx context.Context, tx *sql.Tx, a access.Subject, p *proposal, d api.AssistantDecision) (decisionProof, error) {
	proof := decisionProof{Decision: d, Actor: a, Owner: p.owner, Reviewer: p.reviewer, Target: p.Target, Snapshot: p.snapshot,
		Approval: p.approval, Tool: p.Tool, ExpiresAt: p.ExpiresAt, PolicyRevision: p.PolicyRevision, PolicyEditor: p.policyEditor}
	permission := decisionPermission(d.Action)
	if permission == "" || d.ID != p.ID || p.Revision != d.Revision || p.Receipt.State != "not_sent" || (p.State != "pending" && p.State != "approved") || p.ExpiresAt <= s.Bus.Now().UnixMilli() {
		return proof, access.ErrConflict
	}
	if err := s.Authority.Check(ctx, tx, permission); err != nil {
		return proof, err
	}
	var err error
	switch d.Action {
	case "approve", "reject":
		if p.State != "pending" {
			return proof, access.ErrConflict
		}
		proof.Stamp, err = s.reviewerStamp(ctx, tx, p, a)
		if err != nil || d.Action == "reject" {
			return proof, err
		}
	case "execute", "withdraw":
		if a != p.owner {
			return proof, access.ErrDenied
		}
		if d.Action == "withdraw" {
			proof.Stamp, err = s.GrantStamp(ctx, tx, a, access.ObjectCheck{Point: permission}, access.ObjectCheck{Point: "engine.read", Target: graph.Scope(p.Target.ID)})
			return proof, err
		}
		if p.State != "approved" {
			return proof, access.ErrConflict
		}
		proof.Stamp, err = s.loginStamp(ctx, tx, p.Target.ID)
		if err != nil || proof.Stamp != p.session {
			return proof, access.ErrDenied
		}
		approval, err := s.reviewerStamp(ctx, tx, p, p.reviewer)
		if err != nil || approval != p.approval {
			return proof, access.ErrDenied
		}
	}
	current, err := s.inspectTurn(ctx, tx, p.owner, p.TurnID)
	if err != nil {
		return proof, err
	}
	if current.snapshot != p.snapshot || current.PolicyRevision != p.PolicyRevision || current.Target != p.Target || current.Tool != p.Tool {
		return proof, access.ErrConflict
	}
	p.report = current.report
	return proof, nil
}

func (s *Service) ReviewDecision(ctx context.Context, in api.AssistantDecisionReview) (api.Ticket, error) {
	d := in.Decision
	permission := decisionPermission(d.Action)
	if permission == "" {
		return api.Ticket{}, access.ErrInvalid
	}
	return s.Acknowledge(ctx, "ai.proposal."+d.Action, permission, func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		p, err := s.loadProposal(ctx, tx, a, d.ID)
		if err != nil {
			return nil, err
		}
		return s.inspectDecision(ctx, tx, a, &p, d)
	})
}

func (s *Service) ApplyDecision(ctx context.Context, in api.AssistantDecisionApply) (api.AssistantProposal, error) {
	d := in.Decision
	permission := decisionPermission(d.Action)
	if permission == "" {
		return api.AssistantProposal{}, access.ErrInvalid
	}
	action := "ai.proposal." + d.Action
	var out api.AssistantProposal
	err := s.Run(ctx, action, permission, func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		p, err := s.loadProposal(ctx, tx, a, d.ID)
		if err != nil {
			return err
		}
		if d.Action == "execute" && p.owner == a && p.Receipt.State == "committed" {
			// Idempotent receipt recovery. Never reacquire a saved operation.
			out = p.AssistantProposal
			return nil
		}
		proof, err := s.inspectDecision(ctx, tx, a, &p, d)
		if err != nil {
			return err
		}
		if err = s.ConsumeImpact(ctx, tx, in.Token, action, proof); err != nil {
			return err
		}
		var state, reviewer, approval string
		switch d.Action {
		case "approve":
			raw, err := json.Marshal(a)
			if err != nil {
				return err
			}
			reviewer, approval, state = string(raw), proof.Stamp, "approved"
		case "reject":
			state = "rejected"
		case "withdraw":
			state = "revoked"
		case "execute":
			state = "claimed"
		}
		res, err := tx.ExecContext(ctx, `UPDATE ai_proposals SET state=?,revision=revision+1,
 reviewer=CASE WHEN ?='' THEN reviewer ELSE ? END,approval=CASE WHEN ?='' THEN approval ELSE ? END
 WHERE space_id=? AND id=? AND revision=? AND state=? AND expires_at>?
 AND NOT EXISTS(SELECT 1 FROM ai_tool_receipts WHERE space_id=? AND operation_id=?)`,
			state, reviewer, reviewer, approval, approval, a.Space, p.ID, d.Revision, p.State, s.Bus.Now().UnixMilli(), a.Space, p.ID)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return access.ErrConflict
		}
		if err = p.audit(ctx, tx, s, a, state); err != nil {
			return err
		}
		if state == "claimed" {
			if err = s.saveAndRecord(ctx, tx, a, &p); err != nil {
				return err
			}
		}
		stored, err := s.loadProposal(ctx, tx, a, p.ID)
		if err != nil {
			return err
		}
		out = stored.AssistantProposal
		return nil
	})
	if err != nil {
		return api.AssistantProposal{}, err
	}
	return out, nil
}

// This tool has no external side effects. Claim, formal command, audit and
// receipt commit together. A future external tool would need its own protocol.
func (s *Service) saveAndRecord(ctx context.Context, tx *sql.Tx, a access.Subject, p *proposal) error {
	in := api.SaveGraph{ID: p.Target.ID, Revision: p.Target.Revision, Name: p.Target.Name, Draft: p.report.Draft}
	before, err := fingerprint(in.Draft)
	if err != nil {
		return err
	}
	saved, err := s.Writer.SaveReviewedDraft(ctx, tx, a, in, p.report.Digest, p.ID)
	if err != nil {
		return err
	}
	expected := p.Target
	expected.Revision++
	if saved != expected {
		return access.ErrConflict
	}
	// Do not let a successful return value stand in for the actual mutation.
	stored, _, err := s.Graphs.DraftContext(ctx, tx, a, saved.ID, saved.Revision)
	if err != nil {
		return err
	}
	after, err := fingerprint(stored.Draft)
	if err != nil {
		return err
	}
	if stored.GraphSummary != expected || before != after {
		return access.ErrConflict
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO ai_tool_receipts(space_id,operation_id,state,graph_id,graph_revision,recorded_at)
 VALUES(?,?,'committed',?,?,?)`, a.Space, p.ID, saved.ID, saved.Revision, s.Bus.Now().UnixMilli())
	if err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `UPDATE ai_proposals SET state='saved',revision=revision+1 WHERE space_id=? AND id=? AND state='claimed' AND revision=?`, a.Space, p.ID, p.Revision+1)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return access.ErrConflict
	}
	return p.audit(ctx, tx, s, a, "saved")
}

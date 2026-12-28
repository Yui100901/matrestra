package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Yui100901/matrestra/api"
	graph "github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func (s *Service) loadProposal(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (proposal, error) {
	var p proposal
	var owner, reviewer, tool, spec string
	if !nonce.MatchString(id) {
		return p, access.ErrInvalid
	}
	err := tx.QueryRowContext(ctx, `SELECT p.id,p.tool,p.tool_spec,p.turn_id,p.member_id,p.actor,p.graph_id,p.graph_revision,p.graph_name,p.latest,
 p.policy_revision,p.actor_session,p.snapshot,p.reviewer,p.approval,p.revision,p.state,p.created_at,p.expires_at,t.question,coalesce(g.updated_by,'')
 FROM ai_proposals p JOIN ai_turns t ON t.space_id=p.space_id AND t.id=p.turn_id AND t.member_id=p.member_id
 LEFT JOIN ai_tool_policies g ON g.space_id=p.space_id AND g.tool=p.tool AND g.member_id=p.member_id
 AND g.graph_id=p.graph_id AND g.revision=p.policy_revision AND g.enabled=1
 WHERE p.space_id=? AND p.id=?`, a.Space, id).Scan(&p.ID, &tool, &spec, &p.TurnID, &p.MemberID, &owner, &p.Target.ID, &p.Target.Revision, &p.Target.Name, &p.Target.Latest,
		&p.PolicyRevision, &p.session, &p.snapshot, &reviewer, &p.approval, &p.Revision, &p.State, &p.CreatedAt, &p.ExpiresAt, &p.Question, &p.policyEditor)
	if errors.Is(err, sql.ErrNoRows) {
		return proposal{}, access.ErrDenied
	}
	if err != nil {
		return proposal{}, err
	}
	if err = json.Unmarshal([]byte(owner), &p.owner); err != nil {
		return proposal{}, err
	}
	if tool != saveDraft || p.owner.Space != a.Space || p.owner.Member != p.MemberID || s.Demand(ctx, tx, "engine.read", graph.Scope(p.Target.ID)) != nil {
		return proposal{}, access.ErrDenied
	}
	if !((p.owner == a && s.Authority.Check(ctx, tx, "ai.propose") == nil) || s.Authority.Check(ctx, tx, "ai.approve") == nil) {
		return proposal{}, access.ErrDenied
	}
	if reviewer != "" {
		if err = json.Unmarshal([]byte(reviewer), &p.reviewer); err != nil {
			return proposal{}, err
		}
		p.ApprovedBy = p.reviewer.Member
	}
	if err = json.Unmarshal([]byte(spec), &p.Tool); err != nil {
		return proposal{}, err
	}
	if p.Tool.ID != tool {
		return proposal{}, access.ErrConflict
	}
	p.Actions = []string{}
	if err = s.receipt(ctx, tx, a.Space, &p); err != nil {
		return proposal{}, err
	}
	if (p.State == "pending" || p.State == "approved") && p.ExpiresAt <= s.Bus.Now().UnixMilli() {
		p.State = "expired"
	}
	return p, nil
}

// Receipt lookup is read-only. Even in an inconsistent or imported ledger a
// claim without a matching commit must never be interpreted as "try again".
func (s *Service) receipt(ctx context.Context, tx *sql.Tx, space string, p *proposal) error {
	r := api.AssistantReceipt{OperationID: p.ID, GraphID: p.Target.ID, State: "not_sent"}
	var recorded api.AssistantReceipt
	err := tx.QueryRowContext(ctx, `SELECT operation_id,state,graph_id,graph_revision,recorded_at FROM ai_tool_receipts WHERE space_id=? AND operation_id=?`, space, p.ID).Scan(
		&recorded.OperationID, &recorded.State, &recorded.GraphID, &recorded.Revision, &recorded.At)
	switch {
	case err == nil && p.State == "saved" && recorded.State == "committed" && recorded.GraphID == p.Target.ID && recorded.Revision == p.Target.Revision+1:
		r = recorded
	case err != nil && !errors.Is(err, sql.ErrNoRows):
		return err
	case err == nil || p.State == "claimed" || p.State == "unknown" || p.State == "saved":
		p.State, r.State = "unknown", "unknown"
	}
	p.Receipt = r
	return nil
}

func (s *Service) Proposals(ctx context.Context) (api.AssistantProposals, error) {
	out := api.AssistantProposals{Items: []api.AssistantProposal{}}
	err := s.LocalRead(ctx, "ai.proposal.list", "ai.use", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		review := s.Authority.Check(ctx, tx, "ai.approve") == nil
		if !review && s.Authority.Check(ctx, tx, "ai.propose") != nil {
			return access.ErrDenied
		}
		visible, err := s.ScopeFilter(ctx, tx, "engine.read")
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT id,graph_id FROM ai_proposals WHERE space_id=? AND (? OR member_id=?) ORDER BY created_at DESC,id DESC`, a.Space, review, a.Member)
		if err != nil {
			return err
		}
		defer rows.Close()
		var ids []string
		for len(ids) < 50 && rows.Next() {
			var id, target string
			if err = rows.Scan(&id, &target); err != nil {
				return err
			}
			if visible(graph.Scope(target)) {
				ids = append(ids, id)
			}
		}
		if err = rows.Err(); err != nil {
			return err
		}
		if err = rows.Close(); err != nil {
			return err
		}
		for _, id := range ids {
			p, err := s.loadProposal(ctx, tx, a, id)
			if errors.Is(err, access.ErrDenied) {
				continue
			}
			if err != nil {
				return err
			}
			out.Items = append(out.Items, p.AssistantProposal)
		}
		return nil
	})
	if err != nil {
		return api.AssistantProposals{}, err
	}
	return out, nil
}

func (s *Service) Proposal(ctx context.Context, in api.AssistantOperation) (api.AssistantProposalDetail, error) {
	var out api.AssistantProposalDetail
	err := s.LocalRead(ctx, "ai.proposal.detail", "ai.use", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		p, err := s.loadProposal(ctx, tx, a, in.ID)
		if err != nil {
			return err
		}
		report, _, err := loadReport(ctx, tx, a.Space, p.TurnID)
		if err != nil {
			return err
		}
		if p.State == "pending" || p.State == "approved" {
			for _, action := range []string{"approve", "reject", "execute", "withdraw"} {
				if _, err := s.inspectDecision(ctx, tx, a, &p, api.AssistantDecision{ID: p.ID, Revision: p.Revision, Action: action}); err == nil {
					p.Actions = append(p.Actions, action)
				}
			}
		}
		out = api.AssistantProposalDetail{Proposal: p.AssistantProposal, Report: report}
		return nil
	})
	if err != nil {
		return api.AssistantProposalDetail{}, err
	}
	return out, nil
}

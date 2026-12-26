package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	graph "github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/tasklist"
)

// A visible control can have lost its execution basis while rejection is
// still available. Only inspect local evidence. Never reconcile or start a run.
func (s *Service) controlActions(ctx context.Context, tx *sql.Tx, a access.Subject, r *controlRecord) {
	if !r.CanReview {
		return
	}
	d := api.AssistantDecision{ID: r.ID, Revision: r.Revision, Action: "reject"}
	_, err := s.inspectControl(ctx, tx, a, *r, d)
	r.CanReview = err == nil
	if !r.CanReview {
		return
	}
	d.Action = "approve"
	_, err = s.inspectControl(ctx, tx, a, *r, d)
	r.CanApprove = err == nil
}

func (s *Service) ControlReviews(ctx context.Context, q api.ReviewQuery) (api.ReviewPage, error) {
	var out api.ReviewPage
	err := s.Run(ctx, "ai.control.reviews", "ai.use", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if err := s.Authority.Check(ctx, tx, review); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT id,target FROM ai_controls WHERE space_id=?
 AND state='pending' AND expires_at>? AND member_id!=? AND run_id='' ORDER BY updated_at DESC,id DESC`,
			a.Space, s.Bus.Now().UnixMilli(), a.Member)
		if err != nil {
			return err
		}
		out, err = tasklist.Reviews(q, rows, func(id, target string) (api.ReviewTask, error) {
			r, err := s.visibleControl(ctx, tx, a, id)
			if err != nil {
				return api.ReviewTask{}, err
			}
			s.controlActions(ctx, tx, a, &r)
			return api.ReviewTask{ID: r.ID, Object: r.Policy.Target.ID, Name: r.Impact.Name, Kind: r.Policy.Target.Tool,
				CreatedAt: r.CreatedAt, ExpiresAt: r.ExpiresAt, CanApprove: r.CanApprove, CanReject: r.CanReview}, nil
		})
		return err
	})
	if err != nil {
		return api.ReviewPage{}, err
	}
	return out, nil
}

func (s *Service) ProposalReviews(ctx context.Context, q api.ReviewQuery) (api.ReviewPage, error) {
	var out api.ReviewPage
	err := s.Run(ctx, "ai.proposal.reviews", "ai.use", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if err := s.Authority.Check(ctx, tx, "ai.approve"); err != nil {
			return err
		}
		allow, err := s.ScopeFilter(ctx, tx, "engine.read")
		if err != nil {
			return err
		}
		// Draft policies retain only their latest editor. Fail closed when
		// the editor of the original revision cannot be established.
		rows, err := tx.QueryContext(ctx, `SELECT p.id,p.graph_id FROM ai_proposals p
 JOIN ai_tool_policies t ON t.space_id=p.space_id AND t.tool=p.tool AND t.member_id=p.member_id
 AND t.graph_id=p.graph_id AND t.revision=p.policy_revision
 WHERE p.space_id=? AND p.state='pending' AND p.expires_at>? AND p.member_id!=? AND t.updated_by!=?
 ORDER BY p.created_at DESC,p.id DESC`, a.Space, s.Bus.Now().UnixMilli(), a.Member, a.Member)
		if err != nil {
			return err
		}
		out, err = tasklist.Reviews(q, rows, func(id, target string) (api.ReviewTask, error) {
			var v api.ReviewTask
			if !allow(graph.Scope(target)) {
				return v, nil
			}
			p, err := s.loadProposal(ctx, tx, a, id)
			if err != nil {
				return v, err
			}
			d := api.AssistantDecision{ID: p.ID, Revision: p.Revision, Action: "reject"}
			if _, err := s.inspectDecision(ctx, tx, a, &p, d); err != nil {
				return v, err
			}
			d.Action = "approve"
			_, err = s.inspectDecision(ctx, tx, a, &p, d)
			return api.ReviewTask{ID: p.ID, Object: p.Target.ID, Name: p.Target.Name, Kind: p.Tool.ID,
				CreatedAt: p.CreatedAt, ExpiresAt: p.ExpiresAt, CanApprove: err == nil, CanReject: true}, nil
		})
		return err
	})
	if err != nil {
		return api.ReviewPage{}, err
	}
	return out, nil
}

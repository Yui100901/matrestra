package app

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Yui100901/matrestra/api"
	graph "github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

const (
	saveDraft    = "graph.save_draft"
	policyAction = "ai.tool.policy"
)

// This port is deliberately narrower than the graph application service.
type DraftWriter interface {
	ReviewedTarget(context.Context, *sql.Tx, access.Subject, string, int64) (api.GraphSummary, error)
	SaveReviewedDraft(context.Context, *sql.Tx, access.Subject, api.SaveGraph, string, string) (api.GraphSummary, error)
}

func specification() api.AssistantTool {
	return api.AssistantTool{ID: saveDraft, Label: "保存未发布草稿", Version: 1, Risk: "high", Permission: "engine.edit", Source: "MANUAL", Recovery: "local_receipt"}
}

type installedTool struct {
	Generation    int64
	Specification string
}

func (s *Service) installed(ctx context.Context, tx *sql.Tx) (installedTool, error) {
	if s.Writer == nil || s.Graphs == nil {
		return installedTool{}, access.ErrDenied
	}
	generation, err := s.Bus.Generation(ctx, tx, "engine")
	if err != nil {
		return installedTool{}, access.ErrDenied
	}
	hash, err := fingerprint(specification())
	return installedTool{Generation: generation, Specification: hash}, err
}

type policyRecord struct {
	api.AssistantPolicy
	installedTool
}

func scanPolicy(row scanner) (policyRecord, error) {
	var record policyRecord
	err := row.Scan(&record.Tool, &record.MemberID, &record.MemberRevision, &record.GraphID, &record.Revision, &record.Enabled, &record.Generation, &record.Specification)
	return record, err
}

func readPolicy(ctx context.Context, tx *sql.Tx, space, member, id string) (policyRecord, error) {
	v, err := scanPolicy(tx.QueryRowContext(ctx, `SELECT tool,member_id,member_revision,graph_id,revision,enabled,generation,specification FROM ai_tool_policies
 WHERE space_id=? AND tool=? AND member_id=? AND graph_id=?`, space, saveDraft, member, id))
	if errors.Is(err, sql.ErrNoRows) {
		return policyRecord{}, nil
	}
	return v, err
}

func (s *Service) Tools(ctx context.Context) (api.AssistantTools, error) {
	result := api.AssistantTools{Installed: []api.AssistantTool{}, Policies: []api.AssistantPolicy{}, Members: []api.Recipient{}}
	err := s.Run(ctx, "ai.tools.list", "ai.use", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		manager := s.Authority.Check(ctx, tx, "ai.tools") == nil
		proposer := s.Authority.Check(ctx, tx, "ai.propose") == nil
		if !manager && !proposer {
			return nil
		}
		spec, err := s.installed(ctx, tx)
		if err != nil {
			return nil
		}
		if manager {
			result.Members, err = s.Holders(ctx, tx, "ai.propose")
			if err != nil {
				return err
			}
		}
		rows, err := tx.QueryContext(ctx, `SELECT tool,member_id,member_revision,graph_id,revision,enabled,generation,specification FROM ai_tool_policies
   WHERE space_id=? AND tool=? AND (? OR member_id=?) ORDER BY graph_id,member_id`, a.Space, saveDraft, manager, a.Member)
		if err != nil {
			return err
		}
		defer rows.Close()
		var policies []policyRecord
		for rows.Next() {
			p, err := scanPolicy(rows)
			if err != nil {
				return err
			}
			policies = append(policies, p)
		}
		if err = rows.Err(); err != nil {
			return err
		}
		for _, p := range policies {
			sc := graph.Scope(p.GraphID)
			if s.Demand(ctx, tx, "engine.read", sc) != nil {
				continue
			}
			if p.installedTool != spec {
				p.Enabled = false
			}
			if !manager && (!p.Enabled || p.MemberRevision != a.MemberRevision || s.Demand(ctx, tx, "engine.edit", sc) != nil) {
				continue
			}
			result.Policies = append(result.Policies, p.AssistantPolicy)
		}
		if manager || len(result.Policies) > 0 {
			result.Installed = append(result.Installed, specification())
		}
		return nil
	})
	if err != nil {
		return api.AssistantTools{}, err
	}
	return result, nil
}

type policyDecision struct {
	Actor          access.Subject
	Stamp          string
	Policy         api.AssistantPolicy
	Spec           installedTool
	TargetRevision int64
}

func (s *Service) inspectPolicy(ctx context.Context, tx *sql.Tx, a access.Subject, p api.AssistantPolicy, revision int64) (policyDecision, error) {
	var result policyDecision
	if p.Tool != saveDraft || !nonce.MatchString(p.MemberID) || !nonce.MatchString(p.GraphID) || p.MemberRevision <= 0 || p.Revision < 0 {
		return result, access.ErrInvalid
	}
	current, err := readPolicy(ctx, tx, a.Space, p.MemberID, p.GraphID)
	if err != nil {
		return result, err
	}
	if p.Revision != current.Revision {
		return result, access.ErrConflict
	}
	checks := []access.ObjectCheck{{Point: "ai.tools"}}
	spec := current.installedTool
	if p.Enabled {
		spec, err = s.installed(ctx, tx)
		if err != nil {
			return result, err
		}
		if _, err = s.Writer.ReviewedTarget(ctx, tx, a, p.GraphID, revision); err != nil {
			return result, err
		}
		members, err := s.Holders(ctx, tx, "ai.propose")
		if err != nil {
			return result, err
		}
		present := false
		for _, m := range members {
			if m.ID == p.MemberID && m.Revision == p.MemberRevision {
				present = true
				break
			}
		}
		if !present {
			return result, access.ErrDenied
		}
		checks = append(checks, access.ObjectCheck{Point: "engine.read", Target: graph.Scope(p.GraphID)})
		if current.Enabled && current.installedTool == spec && current.MemberRevision == p.MemberRevision {
			return result, access.ErrConflict
		}
	} else if revision != 0 || !current.Enabled || current.MemberRevision != p.MemberRevision {
		return result, access.ErrConflict
	}
	stamp, err := s.GrantStamp(ctx, tx, a, checks...)
	return policyDecision{Actor: a, Stamp: stamp, Policy: p, Spec: spec, TargetRevision: revision}, err
}

func (s *Service) ReviewPolicy(ctx context.Context, in api.AssistantPolicyReview) (api.Ticket, error) {
	return s.Confirm(ctx, in.Proof, policyAction, "ai.tools", func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		return s.inspectPolicy(ctx, tx, a, in.Policy, in.TargetRevision)
	})
}

func (s *Service) ApplyPolicy(ctx context.Context, in api.AssistantPolicyApply) (api.AssistantPolicy, error) {
	var out api.AssistantPolicy
	err := s.Run(ctx, policyAction, "ai.tools", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		decision, err := s.inspectPolicy(ctx, tx, a, in.Policy, in.TargetRevision)
		if err != nil {
			return err
		}
		if err = s.Consume(ctx, tx, in.Token, policyAction, decision); err != nil {
			return err
		}
		out = decision.Policy
		out.Revision++
		_, err = tx.ExecContext(ctx, `INSERT INTO ai_tool_policies(space_id,tool,member_id,member_revision,graph_id,revision,enabled,generation,specification,updated_by,updated_at)
  VALUES(?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(space_id,tool,member_id,graph_id) DO UPDATE SET member_revision=excluded.member_revision,revision=excluded.revision,enabled=excluded.enabled,generation=excluded.generation,specification=excluded.specification,updated_by=excluded.updated_by,updated_at=excluded.updated_at`, a.Space, out.Tool, out.MemberID, out.MemberRevision, out.GraphID, out.Revision, out.Enabled, decision.Spec.Generation, decision.Spec.Specification, a.Member, s.Bus.Now().UnixMilli())
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE ai_proposals SET state='revoked',revision=revision+1 WHERE space_id=? AND tool=? AND member_id=? AND graph_id=? AND state IN ('pending','approved')`, a.Space, out.Tool, out.MemberID, out.GraphID); err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, policyAction, out.MemberID+"."+out.GraphID)
	})
	if err != nil {
		return api.AssistantPolicy{}, err
	}
	return out, nil
}

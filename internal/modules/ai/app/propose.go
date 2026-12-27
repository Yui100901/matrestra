package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ai/draft"
	graph "github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type proposal struct {
	api.AssistantProposal
	owner, reviewer             access.Subject
	session, snapshot, approval string
	policyEditor                string
	report                      api.AssistantDraft
}

func (p *proposal) audit(ctx context.Context, tx *sql.Tx, s *Service, a access.Subject, action string) error {
	trace := a.Trace(p.Target.ID)
	trace.Cause = p.ID
	return s.Bus.Audit(ctx, tx, trace, "ai.proposal."+action, "ok")
}

func (s *Service) loginStamp(ctx context.Context, tx *sql.Tx, id string) (string, error) {
	raw, err := s.StreamStamp(ctx, tx, access.ObjectCheck{Point: "engine.edit", Target: graph.Scope(id)})
	if err != nil {
		return "", err
	}
	return fingerprint([]byte(raw))
}

// Rebuild a proposal exclusively from the authenticated owner's most recent
// completed turn, live target, applicable tool policy and compiled graph.
// A reviewer needs graph visibility of their own. No grant is transferred.
func (s *Service) inspectTurn(ctx context.Context, tx *sql.Tx, a access.Subject, turnID string) (proposal, error) {
	var p proposal
	if err := s.BackgroundSpace(ctx, tx, a, "ai.propose"); err != nil {
		return p, err
	}
	spec, err := s.installed(ctx, tx)
	if err != nil {
		return p, err
	}
	var revision int64
	var session string
	err = tx.QueryRowContext(ctx, `SELECT t.question,t.session_id,t.revision FROM ai_turns t
 JOIN ai_sessions s ON s.space_id=t.space_id AND s.id=t.session_id AND s.member_id=t.member_id
 WHERE t.space_id=? AND t.id=? AND t.member_id=? AND s.principal_id=? AND t.mode='draft' AND t.state='draft_ready'
 AND s.revision=t.revision AND s.lease=''`, a.Space, turnID, a.Member, a.Principal).Scan(&p.Question, &session, &revision)
	if errors.Is(err, sql.ErrNoRows) {
		return p, access.ErrDenied
	}
	if err != nil {
		return p, err
	}
	report, basis, err := loadReport(ctx, tx, a.Space, turnID)
	if err != nil {
		return p, err
	}
	plan := report.Plan
	if plan.GraphID == "" || !report.Valid || report.Digest == "" {
		return p, access.ErrDenied
	}
	policy, err := readPolicy(ctx, tx, a.Space, a.Member, plan.GraphID)
	if err != nil {
		return p, err
	}
	if !policy.Enabled || policy.MemberRevision != a.MemberRevision || policy.installedTool != spec {
		return p, access.ErrDenied
	}
	grants, err := s.GrantStamp(ctx, tx, a, access.ObjectCheck{Point: "ai.use"}, access.ObjectCheck{Point: "ai.propose"}, access.ObjectCheck{Point: "engine.edit", Target: graph.Scope(plan.GraphID)})
	if err != nil {
		return p, err
	}
	current, err := s.snapshot(ctx, tx, a, &plan)
	if err != nil {
		return p, err
	}
	if current.basis != basis {
		return p, access.ErrConflict
	}
	target, err := s.Writer.ReviewedTarget(ctx, tx, a, plan.GraphID, plan.GraphRevision)
	if err != nil {
		return p, err
	}
	// A new turn, actor or provider cannot evade an unresolved operation on
	// this exact revision. A committed save would already have advanced it.
	var blocked bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM ai_proposals p
 LEFT JOIN ai_tool_receipts r ON r.space_id=p.space_id AND r.operation_id=p.id
 WHERE p.space_id=? AND p.graph_id=? AND p.graph_revision=?
 AND (p.state IN ('claimed','unknown','saved') OR r.operation_id IS NOT NULL))`,
		a.Space, target.ID, target.Revision).Scan(&blocked)
	if err != nil {
		return p, err
	}
	if blocked {
		return p, access.ErrConflict
	}
	raw, err := json.Marshal(report.Draft)
	if err != nil {
		return p, err
	}
	candidate, err := draft.Parse(string(raw))
	if err != nil {
		return p, access.ErrInvalid
	}
	preview, err := s.Graphs.PreviewDraft(ctx, tx, a, api.SaveGraph{ID: target.ID, Revision: target.Revision, Draft: candidate})
	if err != nil {
		return p, err
	}
	checked := draft.Review(draft.Infer(p.Question), candidate, preview)
	if !checked.Valid || checked.Digest != report.Digest {
		return p, access.ErrConflict
	}
	p.owner, p.report = a, report
	p.Tool, p.Target = specification(), target
	p.TurnID, p.MemberID, p.PolicyRevision = turnID, a.Member, policy.Revision
	p.snapshot, err = fingerprint([]any{"save-draft-v1", grants, basis, policy, p.Tool, target, turnID, session, revision, p.Question, report})
	return p, err
}

func (s *Service) Nominate(ctx context.Context, in api.AssistantNominate) (api.AssistantProposal, error) {
	var out api.AssistantProposal
	err := s.Run(ctx, "ai.proposal.submit", "ai.propose", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if in.Tool != saveDraft || !nonce.MatchString(in.TurnID) {
			return access.ErrInvalid
		}
		var id string
		err := tx.QueryRowContext(ctx, `SELECT id FROM ai_proposals WHERE space_id=? AND turn_id=? AND member_id=?`, a.Space, in.TurnID, a.Member).Scan(&id)
		if err == nil {
			prior, e := s.loadProposal(ctx, tx, a, id)
			if e != nil {
				return e
			}
			out = prior.AssistantProposal
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		p, err := s.inspectTurn(ctx, tx, a, in.TurnID)
		if err != nil {
			return err
		}
		p.session, err = s.loginStamp(ctx, tx, p.Target.ID)
		if err != nil {
			return err
		}
		p.ID = rand.Text()
		now := s.Bus.Now()
		actor, err := json.Marshal(a)
		if err != nil {
			return err
		}
		spec, err := json.Marshal(p.Tool)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO ai_proposals(space_id,id,tool,tool_spec,turn_id,member_id,actor,graph_id,graph_revision,graph_name,latest,policy_revision,actor_session,snapshot,revision,state,created_at,expires_at)
   VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,1,'pending',?,?)`, a.Space, p.ID, saveDraft, string(spec), p.TurnID, a.Member, string(actor), p.Target.ID, p.Target.Revision, p.Target.Name, p.Target.Latest, p.PolicyRevision, p.session, p.snapshot, now.UnixMilli(), now.Add(15*time.Minute).UnixMilli())
		if err != nil {
			return err
		}
		if err = p.audit(ctx, tx, s, a, "submit"); err != nil {
			return err
		}
		stored, err := s.loadProposal(ctx, tx, a, p.ID)
		out = stored.AssistantProposal
		return err
	})
	if err != nil {
		return api.AssistantProposal{}, err
	}
	return out, nil
}

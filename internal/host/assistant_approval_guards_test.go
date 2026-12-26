package host

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"net/http"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ai/agent"
	assistant "github.com/Yui100901/matrestra/internal/modules/ai/app"
	"github.com/Yui100901/matrestra/internal/modules/ai/draft"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestAssistantDraftPolicyManagerCannotReview(t *testing.T) {
	h := assistantToolsLab(t)
	manager, err := h.s.Me(h.manager)
	if err != nil {
		t.Fatal(err)
	}
	h.bind(t, manager.Member, h.create(t, "兼任审批人", "ai.use", "ai.approve"), domain.Whole)
	h.configure(t, true)
	for _, action := range []string{"approve", "reject"} {
		p := h.submit(t, "template")
		checkReview(t, h.ProposalReviews, h.manager, "", "", false, false)
		detail, err := h.Proposal(h.manager, api.AssistantOperation{ID: p.ID})
		if err != nil {
			t.Fatal(err)
		}
		if slices.Contains(detail.Proposal.Actions, action) {
			t.Error("policy manager offered", action, "despite empty task list")
		}
		d := proposalReview(p, action)
		ticket, err := h.ReviewDecision(h.manager, d)
		if err == nil || ticket.Token != "" {
			t.Error("policy manager received", action, "ticket")
		}
		if got, err := h.ApplyDecision(h.manager, api.AssistantDecisionApply{Decision: d.Decision, Token: ticket.Token}); err == nil {
			t.Error("policy manager applied", action, "state", got.State)
		}
	}
	// Emulate a previously recorded approval by the editor of that exact
	// policy revision. Even a pending execution ticket must not honor it.
	approved := h.approved(t, h.submit(t, "template"))
	in := h.ticket(t, h.editor, approved, "execute")
	err = h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE ai_tool_policies SET updated_by=?
 WHERE space_id=? AND tool=? AND member_id=? AND graph_id=? AND revision=?`,
			approved.ApprovedBy, manager.Space.ID, approved.Tool.ID, approved.MemberID, approved.Target.ID, approved.PolicyRevision)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	h.refuse(t, in)
	h.verifyDraft(t, 1)
}

func TestAssistantDraftRequiresOriginalPolicyEditor(t *testing.T) {
	h := assistantToolsLab(t)
	h.configure(t, true)
	p := h.submit(t, "template")
	checkReview(t, h.ProposalReviews, h.reviewer, p.ID, "graph.save_draft", true, true)
	in := h.ticket(t, h.reviewer, p, "reject")
	// Only the newest policy revision is available in a restored ledger.
	if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "UPDATE ai_tool_policies SET revision=revision+1 WHERE graph_id=?", p.Target.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	checkReview(t, h.ProposalReviews, h.reviewer, "", "", false, false)
	if _, err := h.ApplyDecision(h.reviewer, in); err == nil {
		t.Fatal("accepted decision for unknown policy editor")
	}
	detail, err := h.Proposal(h.reviewer, api.AssistantOperation{ID: p.ID})
	if err != nil || len(detail.Proposal.Actions) != 0 || detail.Proposal.State != "pending" {
		t.Fatal("old proposal must remain readable without review actions", err)
	}
	if v, err := h.ApplyDecision(h.editor, h.ticket(t, h.editor, p, "withdraw")); err != nil || v.State != "revoked" {
		t.Fatal("owner could not withdraw obsolete proposal", err)
	}
	h.verifyDraft(t, 1)
}

func (h *toolLab) refuse(t *testing.T, in api.AssistantDecisionApply) {
	t.Helper()
	if _, err := h.ApplyDecision(h.editor, in); err == nil {
		t.Fatal("obsolete proposal executed")
	}
	if _, err := h.ReviewDecision(h.editor, api.AssistantDecisionReview{Decision: in.Decision, Proof: operatorProof()}); err == nil {
		t.Fatal("new ticket for obsolete proposal")
	}
}

func TestAssistantProposalBoundaries(t *testing.T) {
	h := assistantToolsLab(t)
	turn, err := h.Ask(h.editor, draftQuestion(h.target, "template"))
	if err != nil {
		t.Fatal(err)
	}
	request := api.AssistantNominate{TurnID: turn.ID, Tool: h.policy.Tool}
	if _, err = h.Nominate(h.editor, request); err == nil {
		t.Fatal("default on")
	}
	h.configure(t, true)
	for _, tool := range []string{"", "graph.publish", "graph.run", "graph.save_draft;run", "permissions.change", "delivery.shell", "production.approve"} {
		if _, err = h.Nominate(h.editor, api.AssistantNominate{Tool: tool, TurnID: turn.ID}); err == nil {
			t.Fatal(tool)
		}
	}
	if _, err = h.Nominate(h.reviewer, request); err == nil {
		t.Fatal("wrong owner")
	}
	readOnly, reader, _ := h.operator(t, "plain", "engine.read", "ai.propose", "ai.use")
	saved := h.policy
	h.policy = api.AssistantPolicy{Tool: saved.Tool, MemberID: readOnly.ID, MemberRevision: readOnly.Revision, GraphID: h.target.ID}
	h.configure(t, true)
	readonlyTurn, err := h.Ask(reader, draftQuestion(h.target, "template"))
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{turn.ID, readonlyTurn.ID} {
		if _, err = h.Nominate(reader, api.AssistantNominate{Tool: saved.Tool, TurnID: id}); err == nil {
			t.Fatal("borrowed editing rights")
		}
	}
	if list, err := h.Tools(reader); err != nil || len(list.Installed) > 0 {
		t.Fatal("write exposed to reader")
	}
	h.policy = saved
	rejected := h.submit(t, "template")
	if _, err = h.Proposal(reader, api.AssistantOperation{ID: rejected.ID}); err == nil {
		t.Fatal("other owner's details")
	}
	if result, err := h.ApplyDecision(h.reviewer, h.ticket(t, h.reviewer, rejected, "reject")); err != nil || result.State != "rejected" {
		t.Fatal(result, err)
	}
	if _, err = h.ReviewDecision(h.reviewer, proposalReview(rejected, "approve")); err == nil {
		t.Fatal("rejected proposal reopened")
	}
	pending := h.submit(t, "template")
	old := h.ticket(t, h.reviewer, pending, "approve")
	if result, err := h.ApplyDecision(h.editor, h.ticket(t, h.editor, pending, "withdraw")); err != nil || result.State != "revoked" {
		t.Fatal(result, err)
	}
	if _, err = h.ApplyDecision(h.reviewer, old); err == nil {
		t.Fatal("withdrawn proposal approved")
	}
	h.verifyDraft(t, 1)
}

func TestAssistantProposalChanges(t *testing.T) {
	h := assistantToolsLab(t)
	h.configure(t, true)
	approved := func() (api.AssistantProposal, api.AssistantDecisionApply) {
		p := h.approved(t, h.submit(t, "template"))
		return p, h.ticket(t, h.editor, p, "execute")
	}
	p, apply := approved()
	otherLogin := mustLogin(t, h.s, "east", "editor", operatorProof().Password)
	if _, err := h.ReviewDecision(otherLogin, proposalReview(p, "execute")); err == nil {
		t.Fatal("new login took over")
	}
	session, err := h.Session(h.editor, api.AssistantSessionRef{})
	if err != nil || len(session.Turns) != 1 {
		t.Fatal(err)
	}
	next := draftQuestion(h.target, "template")
	next.SessionID, next.Revision = session.ID, session.Revision
	if _, err = h.Ask(h.editor, next); err != nil {
		t.Fatal(err)
	}
	h.refuse(t, apply)
	p, apply = approved()
	pending := h.submit(t, "template")
	h.configure(t, false)
	h.configure(t, true)
	h.refuse(t, apply)
	for _, id := range []string{p.ID, pending.ID} {
		if d, err := h.Proposal(h.editor, api.AssistantOperation{ID: id}); err != nil || d.Proposal.State != "revoked" || d.Proposal.Receipt.State != "not_sent" {
			t.Fatal("policy change", d.Proposal, err)
		}
	}
	_, apply = approved()
	h.activate(t, "ai", false)
	h.activate(t, "ai", true)
	h.refuse(t, apply)
	list, err := h.Tools(h.manager)
	if err != nil || len(list.Policies) != 1 || list.Policies[0].Enabled || list.Policies[0].Revision != h.policy.Revision+1 {
		t.Fatal("stale policy after restart", list, err)
	}
	if _, err = h.ReviewPolicy(h.manager, api.AssistantPolicyReview{Policy: h.policy, TargetRevision: h.target.Revision, Proof: operatorProof()}); err == nil {
		t.Fatal("old revision accepted")
	}
	h.policy = list.Policies[0]
	h.configure(t, true)
	p, apply = approved()
	h.now = h.now.Add(16 * time.Minute)
	h.refuse(t, apply)
	if d, err := h.Proposal(h.editor, api.AssistantOperation{ID: p.ID}); err != nil || d.Proposal.State != "expired" || len(d.Proposal.Actions) != 0 {
		t.Fatal("expired", d.Proposal, err)
	}
	_, apply = approved()
	draft := graphExample()
	draft.Nodes[0].Sources = []string{}
	if _, err = h.graphs.Save(h.editor, api.SaveGraph{ID: h.target.ID, Name: h.target.Name, Revision: 1, Draft: draft}); err != nil {
		t.Fatal(err)
	}
	h.refuse(t, apply)
	h.verifyDraft(t, 2)
}

func TestAssistantProposalWithdrawal(t *testing.T) {
	for _, actor := range []string{"owner", "approver"} {
		t.Run(actor, func(t *testing.T) {
			h := assistantToolsLab(t)
			h.configure(t, true)
			p := h.approved(t, h.submit(t, "template"))
			apply := h.ticket(t, h.editor, p, "execute")
			b := h.reviewGrant
			if actor == "owner" {
				b = h.editorGrant
			}
			if err := h.s.Withdraw(h.admin, api.Withdrawal{ID: b.ID, Revision: b.Revision}); err != nil {
				t.Fatal(err)
			}
			h.refuse(t, apply)
			if actor == "approver" {
				h.reviewer = h.editor
			}
			h.verifyDraft(t, 1)
		})
	}
}

type badDraftWriter struct{ assistant.DraftWriter }

func (b badDraftWriter) SaveReviewedDraft(ctx context.Context, tx *sql.Tx, a access.Subject, in api.SaveGraph, digest, cause string) (api.GraphSummary, error) {
	out, err := b.DraftWriter.SaveReviewedDraft(ctx, tx, a, in, digest, cause)
	out.Revision++
	return out, err
}

type phantomDraftWriter struct{ assistant.DraftWriter }

func (w phantomDraftWriter) SaveReviewedDraft(_ context.Context, _ *sql.Tx, _ access.Subject, in api.SaveGraph, _, _ string) (api.GraphSummary, error) {
	return api.GraphSummary{ID: in.ID, Name: in.Name, Revision: in.Revision + 1}, nil
}

func TestAssistantProposalUncertainReceipt(t *testing.T) {
	h := assistantToolsLab(t)
	h.configure(t, true)
	p := h.approved(t, h.submit(t, "template"))
	apply := h.ticket(t, h.editor, p, "execute")
	h.Writer = nil
	h.refuse(t, apply)
	h.Writer = phantomDraftWriter{h.graphs}
	if _, err := h.ApplyDecision(h.editor, apply); err == nil {
		t.Fatal("receipt without a graph mutation")
	}
	h.Writer = badDraftWriter{h.graphs}
	if _, err := h.ApplyDecision(h.editor, apply); err == nil {
		t.Fatal("accepted mismatched command result")
	}
	h.verifyDraft(t, 1)
	h.Writer = h.graphs
	ref := api.AssistantOperation{ID: p.ID}
	before, err := h.Proposal(h.editor, ref)
	if err != nil || before.Proposal.Receipt.State != "not_sent" || !slices.Contains(before.Proposal.Actions, "execute") {
		t.Fatal("missing rollback", err)
	}
	me, err := h.s.Me(h.editor)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate an imported ledger whose external outcome cannot be established.
	if err = h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO ai_tool_receipts(space_id,operation_id,state,graph_id,graph_revision,recorded_at) VALUES(?,?,'unknown',?,0,?)", me.Space.ID, p.ID, p.Target.ID, h.now.UnixMilli())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	another, err := h.Ask(h.editor, draftQuestion(h.target, "template"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = h.Nominate(h.editor, api.AssistantNominate{Tool: h.policy.Tool, TurnID: another.ID}); err == nil {
		t.Fatal("new turn bypassed unresolved outcome")
	}
	h.refuse(t, apply)
	after, err := h.Proposal(h.reviewer, ref)
	if err != nil || after.Proposal.State != "unknown" || after.Proposal.Receipt.State != "unknown" || len(after.Proposal.Actions) != 0 {
		t.Fatal("indeterminate result", err)
	}
	h.verifyDraft(t, 1)
}

func TestAssistantProposalCredentialChange(t *testing.T) {
	h := assistantToolsLab(t)
	provider := bindAssistant(t, h.roleLab, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := json.Marshal(draft.Template(draft.Infer("并行等待")))
		assistantReply(w, string(raw))
	}, "ai.propose", "engine.read", "engine.edit")
	h.Service = provider.Service
	h.Graphs, h.Writer = h.graphs, h.graphs
	if path := os.Getenv("MATRESTRA_TEST_AGENT"); path != "" {
		h.Driver = agent.New("", path)
	}
	h.editor = provider.caller
	h.policy.MemberID, h.policy.MemberRevision = provider.person.ID, provider.person.Revision
	h.configure(t, true)
	p := h.approved(t, h.submit(t, "combined"))
	apply := h.ticket(t, h.editor, p, "execute")
	provider.credential(t, api.VaultChange{Action: "rotate", ID: provider.primary.ID, Revision: provider.primary.Revision}, rand.Text())
	h.refuse(t, apply)
	if provider.hits.Load() != 1 {
		t.Fatal("decision retried model")
	}
	h.verifyDraft(t, 1)
}

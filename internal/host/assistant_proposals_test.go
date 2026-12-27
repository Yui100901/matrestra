package host

import (
	"context"
	"crypto/rand"
	"slices"
	"sync"
	"testing"

	"github.com/Yui100901/matrestra/api"
)

func (h *toolLab) submit(t *testing.T, method string) api.AssistantProposal {
	t.Helper()
	turn, err := h.Ask(h.editor, draftQuestion(h.target, method))
	if err != nil || turn.State != "draft_ready" {
		t.Fatal("suggest", turn.State, err)
	}
	in := api.AssistantNominate{Tool: h.policy.Tool, TurnID: turn.ID}
	p, err := h.Nominate(h.editor, in)
	if err != nil || p.ID == "" || p.State != "pending" || p.Receipt.State != "not_sent" || p.Target != h.target || p.MemberID != h.policy.MemberID || p.PolicyRevision != h.policy.Revision || p.ExpiresAt <= p.CreatedAt {
		t.Fatal("submit", p, err)
	}
	again, err := h.Nominate(h.editor, in)
	if err != nil || again.ID != p.ID {
		t.Fatal("duplicate", err)
	}
	return p
}

func proposalReview(p api.AssistantProposal, action string) api.AssistantDecisionReview {
	return api.AssistantDecisionReview{Decision: api.AssistantDecision{ID: p.ID, Action: action, Revision: p.Revision}}
}

func (h *toolLab) ticket(t *testing.T, ctx context.Context, p api.AssistantProposal, action string) api.AssistantDecisionApply {
	t.Helper()
	in := proposalReview(p, action)
	ticket, err := h.ReviewDecision(ctx, in)
	if err != nil || ticket.Token == "" {
		t.Fatal("ticket", action, err)
	}
	return api.AssistantDecisionApply{Decision: in.Decision, Token: ticket.Token}
}

func (h *toolLab) approved(t *testing.T, p api.AssistantProposal) api.AssistantProposal {
	t.Helper()
	in := h.ticket(t, h.reviewer, p, "approve")
	result, err := h.ApplyDecision(h.reviewer, in)
	if err != nil || result.State != "approved" || result.ApprovedBy == "" || result.ApprovedBy == p.MemberID || result.Revision != p.Revision+1 {
		t.Fatal("approval", result, err)
	}
	if _, err = h.ApplyDecision(h.reviewer, in); err == nil {
		t.Fatal("duplicate approval")
	}
	return result
}

func (h *toolLab) verifyDraft(t *testing.T, revision int64) {
	t.Helper()
	ref := api.GraphRef{ID: h.target.ID}
	current, err := h.graphs.Detail(h.reviewer, ref)
	if err != nil || current.Revision != revision || current.Name != h.target.Name || current.Latest != 0 || len(current.Versions) != 0 {
		t.Fatal("target", current.GraphSummary, err)
	}
	runs, err := h.graphs.History(h.reviewer, ref)
	if err != nil || len(runs) != 0 {
		t.Fatal("started run", err)
	}
}

func TestAssistantProposal(t *testing.T) {
	h := assistantToolsLab(t)
	h.configure(t, true)
	p := h.submit(t, "template")
	ref := api.AssistantOperation{ID: p.ID}
	detail, err := h.Proposal(h.reviewer, ref)
	if err != nil || !detail.Report.Valid || !slices.Equal(detail.Proposal.Actions, []string{"approve", "reject"}) {
		t.Fatal(detail.Proposal, err)
	}
	if _, err = h.Proposal(h.manager, ref); err == nil {
		t.Fatal("policy manager saw a proposal")
	}
	list, err := h.Proposals(h.reviewer)
	if err != nil || len(list.Items) != 1 || list.Items[0].ID != p.ID {
		t.Fatal("queue", list, err)
	}
	for _, action := range []string{"approve", "reject", "execute", "publish", "run", "trigger", "shell", "grant", "production.approve"} {
		if _, err = h.ReviewDecision(h.editor, proposalReview(p, action)); err == nil {
			t.Fatal("self approval or unknown action", action)
		}
	}
	p = h.approved(t, p)
	if _, err = h.ReviewDecision(h.reviewer, proposalReview(p, "execute")); err == nil {
		t.Fatal("reviewer executed")
	}
	h.verifyDraft(t, 1)
	apply := h.ticket(t, h.editor, p, "execute")
	for _, alter := range []func(*api.AssistantDecision){
		func(d *api.AssistantDecision) { d.ID = rand.Text() },
		func(d *api.AssistantDecision) { d.Revision++ },
		func(d *api.AssistantDecision) { d.Action = "withdraw" },
	} {
		changed := apply
		alter(&changed.Decision)
		if _, err = h.ApplyDecision(h.editor, changed); err == nil {
			t.Fatal("ticket substitution")
		}
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			saved, err := h.ApplyDecision(h.editor, apply)
			if err != nil || saved.State != "saved" || saved.Receipt.State != "committed" || saved.Receipt.Revision != 2 || saved.Receipt.GraphID != p.Target.ID || saved.Receipt.OperationID != p.ID {
				t.Error("concurrent submit", saved, err)
			}
		})
	}
	wg.Wait()
	h.verifyDraft(t, 2)
	checkAIConsumption(t, h.roleLab, "ai.proposal.execute", 1, 0)
	h.configure(t, false)
	for _, ctx := range []context.Context{h.reviewer, h.editor} {
		after, err := h.Proposal(ctx, ref)
		if err != nil || after.Proposal.Receipt.State != "committed" || len(after.Proposal.Actions) != 0 {
			t.Fatal("receipt", err)
		}
	}
	me, err := h.s.Me(h.editor)
	if err != nil {
		t.Fatal(err)
	}
	records, err := h.bus.History(t.Context(), me.Space.ID, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	var actions []string
	for _, r := range records {
		actions = append(actions, r.Action)
	}
	if !slices.Equal(actions, []string{"ai.proposal.submit", "ai.proposal.approved", "ai.proposal.claimed", "engine.save", "ai.proposal.saved"}) {
		t.Fatal(records)
	}
}

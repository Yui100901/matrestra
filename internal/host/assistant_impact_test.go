package host

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ai"
	assistant "github.com/Yui100901/matrestra/internal/modules/ai/app"
	"github.com/Yui100901/matrestra/internal/modules/ai/model"
	"github.com/Yui100901/matrestra/internal/modules/vault"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func checkAIConsumption(t *testing.T, h *roleLab, operation string, impact, identity int) {
	t.Helper()
	var gotImpact, gotIdentity int
	err := h.db.Read().QueryRow(`SELECT count(*) FILTER (WHERE action='impact.consume'),
 count(*) FILTER (WHERE action='confirmation.consume') FROM audit_records WHERE target=? AND outcome='ok'`,
		operation).Scan(&gotImpact, &gotIdentity)
	if err != nil || gotImpact != impact || gotIdentity != identity {
		t.Fatal(operation, "impact", gotImpact, "identity", gotIdentity, err)
	}
}

func TestAssistantOrderImpact(t *testing.T) {
	h := featureFixture(t, vault.Bundle, ai.Bundle)
	_, actor, binding := h.operator(t, "models", "ai.use", "ai.manage")
	catalog, err := model.New(`[
 {"id":"east","model":"one","endpoint":"https://east.example/chat","timeoutMs":500},
 {"id":"backup","model":"two","endpoint":"https://east.example/other","timeoutMs":500},
 {"id":"west","model":"three","endpoint":"https://west.example/chat","timeoutMs":500}
 ]`, nil)
	if err != nil {
		t.Fatal(err)
	}
	s := &assistant.Service{Runtime: h.runtime(), Models: catalog}
	settings, err := s.ModelSettings(actor)
	if err != nil {
		t.Fatal(err)
	}
	order := settings.Order
	order.IDs = []string{"east"}
	preview := func(p api.AssistantOrder, proof bool, count int) {
		t.Helper()
		v, err := s.OrderPreview(actor, p)
		if err != nil || v.RequiresProof != proof || len(v.Current) != count || len(v.Next) != len(p.IDs) {
			t.Fatal("model impact", v, err)
		}
	}
	preview(order, true, 0)
	if _, err = s.ReviewOrder(actor, api.AssistantOrderReview{Order: order}); err == nil {
		t.Fatal("enabled external host without identity proof")
	}
	order = saveAIOrder(t, s, actor, order)
	order.IDs = []string{"backup", "east"}
	preview(order, false, 1)
	order = saveAIOrder(t, s, actor, order)
	order.BudgetMS = 4000
	ack := func() api.AssistantOrderApply {
		t.Helper()
		ticket, err := s.ReviewOrder(actor, api.AssistantOrderReview{Order: order})
		if err != nil {
			t.Fatal(err)
		}
		return api.AssistantOrderApply{Order: order, Token: ticket.Token}
	}
	before := ack()
	add := before
	add.Order.IDs = []string{"east", "west"}
	preview(add.Order, true, 2)
	if _, err = s.ApplyOrder(actor, add); !errors.Is(err, access.ErrConflict) {
		t.Fatal("budget confirmation added an external destination", err)
	}
	other := mustLogin(t, h.s, "east", "models", operatorProof().Password)
	if _, err = s.ApplyOrder(other, before); !errors.Is(err, access.ErrDenied) {
		t.Fatal("another login used the ticket", err)
	}
	h.now = h.now.Add(2 * time.Minute)
	if _, err = s.ApplyOrder(actor, before); !errors.Is(err, access.ErrDenied) {
		t.Fatal("expired budget confirmation", err)
	}
	order = saveAIOrder(t, s, actor, order)
	order.IDs = []string{"east"}
	stale := ack()
	s.Models, err = model.New(`[{"id":"east","model":"one","endpoint":"https://new.example/chat","timeoutMs":500}]`, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.ApplyOrder(actor, stale); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale catalogue changed the routing", err)
	}
	order.Catalog = s.Models.Revision()
	preview(order, true, 0)
	order.IDs = []string{}
	order = saveAIOrder(t, s, actor, order)
	if after, err := s.ModelSettings(actor); err != nil || after.State != "disabled" || len(after.Order.IDs) != 0 {
		t.Fatal("implicit fallback", after.State, err)
	}
	order.BudgetMS = 5000
	stale = ack()
	if err := h.s.Withdraw(h.admin, withdraw(binding)); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ApplyOrder(actor, stale); !errors.Is(err, access.ErrDenied) {
		t.Fatal("revoked manager", err)
	}
	checkAIConsumption(t, h, "ai.models.configure", 3, 1)
}

func TestAssistantProposalImpact(t *testing.T) {
	h := assistantToolsLab(t)
	h.configure(t, true)
	first, second := h.submit(t, "template"), h.submit(t, "template")
	approve := h.ticket(t, h.reviewer, first, "approve")
	for _, d := range []api.AssistantDecision{
		proposalReview(first, "reject").Decision, proposalReview(second, "approve").Decision,
	} {
		if _, err := h.ApplyDecision(h.reviewer, api.AssistantDecisionApply{Token: approve.Token, Decision: d}); err == nil {
			t.Fatal("changed decision or proposal", d)
		}
	}
	approved, err := h.ApplyDecision(h.reviewer, approve)
	if err != nil {
		t.Fatal(err)
	}
	execute := h.ticket(t, h.editor, approved, "execute")
	if _, err = h.ApplyDecision(h.editor, h.ticket(t, h.editor, approved, "withdraw")); err != nil {
		t.Fatal(err)
	}
	h.refuse(t, execute)
	h.verifyDraft(t, 1)
	checkAIConsumption(t, h.roleLab, "ai.proposal.approve", 1, 0)
	checkAIConsumption(t, h.roleLab, "ai.proposal.withdraw", 1, 0)
	checkAIConsumption(t, h.roleLab, "ai.proposal.execute", 0, 0)
}

func TestAssistantControlImpact(t *testing.T) {
	c := controlFlow(t)
	p := c.policy
	p.Enabled = true
	if v, err := c.ControlPolicyPreview(c.manager, p); err != nil || v.Published != 1 || v.Steps != len(graphExample().Nodes) {
		t.Fatal("control policy preview", v, err)
	}
	if _, err := c.ControlPolicyReview(c.manager, api.ControlPolicyReview{Policy: p}); err == nil {
		t.Fatal("enabled a restricted tool without proof")
	}
	c.set(t, true)
	preview := func(ctx context.Context, r api.ControlRecord, action string, proof bool) {
		t.Helper()
		d := controlDecision(r, action)
		v, err := c.ControlDecisionPreview(ctx, d.Decision)
		if err != nil || v.RequiresProof != proof || v.Record.ID != r.ID || v.Record.Policy != r.Policy {
			t.Fatal("control decision preview", action, err)
		}
	}
	first := c.submit(t)
	preview(c.reviewer, first, "approve", true)
	preview(c.reviewer, first, "reject", false)
	preview(c.owner, first, "withdraw", false)
	approve := controlDecision(first, "approve").Decision
	if _, err := c.ControlDecisionReview(c.reviewer, api.AssistantDecisionReview{Decision: approve}); err == nil {
		t.Fatal("release without proof")
	}
	reject := c.proof(t, c.reviewer, first, "reject")
	if _, err := c.ControlDecisionApply(c.reviewer, api.AssistantDecisionApply{Decision: approve, Token: reject.Token}); err == nil {
		t.Fatal("rejection ticket released execution")
	}
	release := c.proof(t, c.reviewer, first, "approve")
	if _, err := c.ControlDecisionApply(c.reviewer, reject); err != nil {
		t.Fatal(err)
	}
	second := c.submit(t)
	release.Decision.ID = second.ID
	if _, err := c.ControlDecisionApply(c.reviewer, release); err == nil {
		t.Fatal("verification released a different proposal")
	}
	approved := c.decide(t, c.reviewer, second, "approve")
	preview(c.owner, approved, "execute", false)
	execute := c.proof(t, c.owner, approved, "execute")
	other := mustLogin(t, c.s, "east", "requester", operatorProof().Password)
	if _, err := c.ControlDecisionPreview(other, execute.Decision); err == nil {
		t.Fatal("new login took over execution")
	}
	c.decide(t, c.owner, approved, "withdraw")
	if _, err := c.ControlDecisionApply(c.owner, execute); err == nil {
		t.Fatal("executed after withdrawal")
	}
	// Moving an enabled policy to a new target revision also needs proof.
	// A confirmation for removing the old permission cannot authorize it.
	pending := c.submit(t)
	off := c.policy
	off.Enabled = false
	disable, err := c.ControlPolicyReview(c.manager, api.ControlPolicyReview{Policy: off})
	if err != nil {
		t.Fatal(err)
	}
	updated, err := c.graphs.Save(c.owner, api.SaveGraph{ID: off.Target.ID, Revision: off.Target.Revision, Name: "新修订", Draft: graphExample()})
	if err != nil {
		t.Fatal(err)
	}
	c.policy.Target.Revision = updated.Revision
	if v, err := c.ControlPolicyPreview(c.manager, c.policy); err != nil || v.Name != updated.Name {
		t.Fatal("updated grant preview", v, err)
	}
	if _, err := c.ControlPolicyReview(c.manager, api.ControlPolicyReview{Policy: c.policy}); err == nil {
		t.Fatal("changed policy without identity proof")
	}
	if _, err := c.ControlPolicyApply(c.manager, api.ControlPolicyApply{Policy: c.policy, Token: disable.Token}); err == nil {
		t.Fatal("shutdown ticket updated a policy")
	}
	c.set(t, true)
	if v, err := c.ControlReceipt(c.owner, api.ControlRef{ID: pending.ID}); err != nil || v.State != "revoked" {
		t.Fatal("pending request survived policy update", v.State, err)
	}
	c.set(t, false)
	checkAIConsumption(t, c.roleLab, "ai.control.policy", 1, 2)
	checkAIConsumption(t, c.roleLab, "ai.control.approve", 0, 1)
	checkAIConsumption(t, c.roleLab, "ai.control.reject", 1, 0)
	checkAIConsumption(t, c.roleLab, "ai.control.withdraw", 1, 0)
	checkAIConsumption(t, c.roleLab, "ai.control.execute", 0, 0)
}

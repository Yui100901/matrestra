package host

import (
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ai"
	"github.com/Yui100901/matrestra/internal/modules/delivery"
	"github.com/Yui100901/matrestra/internal/modules/engine"
	"github.com/Yui100901/matrestra/internal/modules/nodes"
	sshmod "github.com/Yui100901/matrestra/internal/modules/ssh"
	"github.com/Yui100901/matrestra/internal/modules/vault"
)

// Same space, same reviewer, same browser session and valid access to both
// objects. Only the operation and the typed confirmation must distinguish them.
func TestAssistantProductionApprovalIsolation(t *testing.T) {
	lab := newProjectLab(t, nodes.Bundle, vault.Bundle, sshmod.Bundle, engine.Bundle, delivery.Bundle, ai.Bundle)
	project := lab.changeProject(t, api.ProjectChange{Action: "create", Name: "审批隔离"}).ID
	user, actor, binding := lab.operator(t, "integrator", "projects.read", "projects.automate", "nodes.read", "vault.use", "ssh.read", "ssh.use",
		"delivery.read", "delivery.sources", "delivery.checkout", "delivery.artifacts", "delivery.targets", "delivery.deploy", "delivery.reconcile",
		"delivery.execute")
	release := prepareTransfers(t, localRepository(t, lab, project, user, actor, binding), "production")
	h := toolsFor(t, lab.roleLab)
	_, both, _ := h.operator(t, "both", "projects.read", "delivery.read", "delivery.artifacts", "delivery.targets", "engine.read", "ai.use", "ai.approve")
	h.configure(t, true)
	p := h.submit(t, "template")
	change := release.target.DeployConfig
	change.Name = "new target label"
	approveDraft := h.ticket(t, both, p, "approve")
	ticket, err := release.svc.ReviewTarget(both, api.TargetReview{Config: change})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := release.svc.ApplyTarget(both, api.TargetApply{Config: change, Token: approveDraft.Token}); err == nil {
		t.Fatal("draft ticket changed production")
	}
	wrong := approveDraft
	wrong.Token = ticket.Token
	if _, err := h.ApplyDecision(both, wrong); err == nil {
		t.Fatal("production ticket approved draft")
	}
	if approved, err := h.ApplyDecision(both, approveDraft); err != nil || approved.State != "approved" {
		t.Fatal("valid draft decision", err)
	}
	// An independent change to a target must survive disabling the assistant.
	h.activate(t, "ai", false)
	if updated, err := release.svc.ApplyTarget(both, api.TargetApply{Config: change, Token: ticket.Token}); err != nil || updated.Name != change.Name {
		t.Fatal("valid target change", err)
	}
	if release.sends != 0 || release.switches != 0 {
		t.Fatal("approval dispatched an operation")
	}
	h.activate(t, "ai", true)
	after, err := h.Proposal(both, api.AssistantOperation{ID: p.ID})
	if err != nil || after.Proposal.State != "revoked" || after.Proposal.Receipt.State != "not_sent" {
		t.Fatal("draft decision survived disable", err)
	}
	h.verifyDraft(t, 1)
}

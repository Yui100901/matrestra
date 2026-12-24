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
		"delivery.request", "delivery.execute", "delivery.rollback")
	release := prepareTransfers(t, localRepository(t, lab, project, user, actor, binding), "production")
	h := toolsFor(t, lab.roleLab)
	_, both, _ := h.operator(t, "both", "projects.read", "delivery.read", "delivery.artifacts", "delivery.approve", "engine.read", "ai.use", "ai.approve")
	h.configure(t, true)
	p := h.submit(t, "template")
	r := release.previewRelease(t, releaseInput(release.file.ID, "", release.target))
	r = release.transitionRelease(t, actor, r, "request")
	approveDraft := h.ticket(t, both, p, "approve")
	approveRelease := release.releaseTicket(t, both, r, "approve")
	swapped := approveRelease
	swapped.Token = approveDraft.Token
	if _, err := release.svc.ApplyRelease(both, swapped); err == nil {
		t.Fatal("draft ticket approved production")
	}
	wrong := approveDraft
	wrong.Token = approveRelease.Token
	if _, err := h.ApplyDecision(both, wrong); err == nil {
		t.Fatal("production ticket approved draft")
	}
	if approved, err := h.ApplyDecision(both, approveDraft); err != nil || approved.State != "approved" {
		t.Fatal("valid draft decision", err)
	}
	state, err := release.svc.ReleaseDetail(both, r.ReleaseRef)
	if err != nil || state.State != "pending" || state.Approver != "" {
		t.Fatal("production decision leaked", err)
	}
	// Stopping the assistant revokes the draft approval, but cannot cancel
	// or consume a separate release confirmation held by the same reviewer.
	h.activate(t, "ai", false)
	if approved, err := release.svc.ApplyRelease(both, approveRelease); err != nil || approved.State != "approved" {
		t.Fatal("valid production fixture", err)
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

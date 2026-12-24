package host

import (
	"context"
	"crypto/rand"
	"errors"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ai"
	assistant "github.com/Yui100901/matrestra/internal/modules/ai/app"
	"github.com/Yui100901/matrestra/internal/modules/engine"
	graphs "github.com/Yui100901/matrestra/internal/modules/engine/app"
	"github.com/Yui100901/matrestra/internal/modules/vault"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type toolLab struct {
	*roleLab
	*assistant.Service
	graphs                    *graphs.Service
	manager, editor, reviewer context.Context
	editorMember              api.Member
	editorGrant, reviewGrant  api.Binding
	target                    api.GraphSummary
	policy                    api.AssistantPolicy
}

func assistantToolsLab(t *testing.T) *toolLab {
	t.Helper()
	return toolsFor(t, featureFixture(t, vault.Bundle, engine.Bundle, ai.Bundle))
}

func toolsFor(t *testing.T, lab *roleLab) *toolLab {
	t.Helper()
	h := &toolLab{roleLab: lab}
	_, h.manager, _ = h.operator(t, "toolowner", "ai.use", "ai.tools", "engine.read")
	h.editorMember, h.editor, h.editorGrant = h.operator(t, "editor", "ai.use", "ai.propose", "ai.approve", "engine.read", "engine.edit", "engine.create", "engine.publish")
	_, h.reviewer, h.reviewGrant = h.operator(t, "auditor", "ai.use", "ai.approve", "engine.read")
	h.graphs = graphService(t, lab)
	h.Service = &assistant.Service{Runtime: h.runtime(), Graphs: h.graphs, Writer: h.graphs}
	h.target = h.createTarget(t, graphExample())
	h.policy = api.AssistantPolicy{Tool: "graph.save_draft", GraphID: h.target.ID, MemberID: h.editorMember.ID, MemberRevision: h.editorMember.Revision}
	return h
}

func (h *toolLab) createTarget(t *testing.T, d api.GraphDraft) api.GraphSummary {
	t.Helper()
	record, err := h.graphs.Save(h.editor, api.SaveGraph{Name: "测试草稿", Draft: d})
	if err != nil {
		t.Fatal(err)
	}
	return record
}

func (h *toolLab) policyTicket(t *testing.T, enabled bool) api.AssistantPolicyApply {
	t.Helper()
	p := h.policy
	p.Enabled = enabled
	rev := int64(0)
	if enabled {
		rev = h.target.Revision
	}
	ticket, err := h.ReviewPolicy(h.manager, api.AssistantPolicyReview{Policy: p, TargetRevision: rev, Proof: operatorProof()})
	if err != nil {
		t.Fatal(err)
	}
	return api.AssistantPolicyApply{Token: ticket.Token, Policy: p, TargetRevision: rev}
}

func (h *toolLab) configure(t *testing.T, on bool) {
	t.Helper()
	p, err := h.ApplyPolicy(h.manager, h.policyTicket(t, on))
	if err != nil || p.Enabled != on {
		t.Fatal(p, err)
	}
	h.policy = p
}

func TestAssistantPolicy(t *testing.T) {
	h := assistantToolsLab(t)
	if list, err := h.Tools(h.editor); err != nil || len(list.Installed) != 0 || len(list.Policies) != 0 {
		t.Fatal("default", err)
	}
	if list, err := h.Tools(h.manager); err != nil || len(list.Installed) != 1 || list.Installed[0].Risk != "low" || list.Installed[0].Permission != "engine.edit" || list.Installed[0].Recovery != "local_receipt" || len(list.Policies) != 0 || len(list.Members) != 1 {
		t.Fatal("manager", list, err)
	}
	on := h.policyTicket(t, true)
	other := h.createTarget(t, graphExample())
	paused := graphExample()
	paused.Nodes[0].Sources = []string{}
	blocked := h.createTarget(t, paused)
	for _, change := range []func(*api.AssistantPolicyApply){
		func(c *api.AssistantPolicyApply) { c.Policy.GraphID = other.ID },
		func(c *api.AssistantPolicyApply) { c.Policy.GraphID = blocked.ID },
		func(c *api.AssistantPolicyApply) { c.Policy.MemberRevision++ },
		func(c *api.AssistantPolicyApply) { c.Policy.MemberID = rand.Text() },
		func(c *api.AssistantPolicyApply) { c.Policy.Tool = "graph.publish" },
		func(c *api.AssistantPolicyApply) { c.TargetRevision++ },
	} {
		bad := on
		change(&bad)
		if _, err := h.ApplyPolicy(h.manager, bad); err == nil {
			t.Fatal("substitution")
		}
	}
	if _, err := h.ApplyPolicy(h.editor, on); !errors.Is(err, access.ErrDenied) {
		t.Fatal("wrong session", err)
	}
	h.Writer = nil
	if data, err := h.Tools(h.manager); err != nil || len(data.Installed) != 0 {
		t.Fatal(data, err)
	}
	if _, err := h.ApplyPolicy(h.manager, on); err == nil {
		t.Fatal("uninstalled writer")
	}
	h.Writer = h.graphs
	policy, err := h.ApplyPolicy(h.manager, on)
	if err != nil {
		t.Fatal(err)
	}
	h.policy = policy
	if _, err := h.ApplyPolicy(h.manager, on); err == nil {
		t.Fatal("replayed")
	}
	// Reading another person's suggestion must not invalidate any policy.
	turn, err := h.Ask(h.reviewer, draftQuestion(h.target, "template"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = h.Session(h.reviewer, api.AssistantSessionRef{ID: turn.SessionID}); err != nil {
		t.Fatal(err)
	}
	if list, err := h.Tools(h.editor); err != nil || len(list.Installed) != 1 || len(list.Policies) != 1 || len(list.Members) != 0 {
		t.Fatal(list, err)
	}
	if list, err := h.Tools(h.reviewer); err != nil || len(list.Installed) > 0 || len(list.Policies) > 0 {
		t.Fatal(list, err)
	}
	h.configure(t, false)
	h.configure(t, true)
	h.activate(t, "engine", false)
	h.activate(t, "engine", true)
	if list, err := h.Tools(h.editor); err != nil || len(list.Installed) > 0 {
		t.Fatal("stale engine policy", err)
	}
	h.configure(t, true)
	h.activate(t, "ai", false)
	h.activate(t, "ai", true)
	if list, err := h.Tools(h.editor); err != nil || len(list.Installed) > 0 {
		t.Fatal("stale AI policy", err)
	}
}

func TestAssistantCannotRestorePausedManualSource(t *testing.T) {
	h := assistantToolsLab(t)
	d := graphExample()
	d.Nodes[0].Sources = []string{}
	ref := publishGraph(t, h.graphs, h.editor, d)
	next, err := h.graphs.Save(h.editor, api.SaveGraph{ID: ref.ID, Revision: 1, Name: "待复核", Draft: graphExample()})
	if err != nil {
		t.Fatal(err)
	}
	p := h.policy
	p.GraphID = next.ID
	p.Enabled = true
	if _, err = h.ReviewPolicy(h.manager, api.AssistantPolicyReview{Policy: p, TargetRevision: next.Revision, Proof: operatorProof()}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("active manual source is paused", err)
	}
}

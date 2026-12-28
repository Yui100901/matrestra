package host

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ai"
	assistant "github.com/Yui100901/matrestra/internal/modules/ai/app"
	"github.com/Yui100901/matrestra/internal/modules/engine"
	graphs "github.com/Yui100901/matrestra/internal/modules/engine/app"
	"github.com/Yui100901/matrestra/internal/modules/vault"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

type controlLab struct {
	*roleLab
	*assistant.Service
	manager, owner, reviewer context.Context
	reviewGrant              api.Binding
	policy                   api.ControlPolicy
	graphs                   *graphs.Service
}

func controlFlow(t *testing.T, extras ...module.Bundle) *controlLab {
	t.Helper()
	h := featureFixture(t, append([]module.Bundle{vault.Bundle, engine.Bundle, ai.Bundle}, extras...)...)
	c := &controlLab{roleLab: h, graphs: graphService(t, h)}
	c.Service = &assistant.Service{Runtime: h.runtime(), Flows: c.graphs}
	_, c.manager, _ = h.operator(t, "ownerpolicy", "ai.use", "ai.configure", "ai.review", "engine.read")
	m, ctx, _ := h.operator(t, "requester", "ai.use", "ai.request", "ai.review", "engine.read", "engine.run", "engine.edit", "engine.publish", "engine.create")
	c.owner = ctx
	_, c.reviewer, c.reviewGrant = h.operator(t, "reviewer", "ai.use", "ai.review", "engine.read")
	g := graphExample()
	v := "3"
	g.Nodes[0].Parameters[0].Default = &v
	ref := publishGraph(t, c.graphs, c.owner, g)
	d, err := c.graphs.Detail(c.owner, ref)
	if err != nil {
		t.Fatal(err)
	}
	c.policy = api.ControlPolicy{MemberID: m.ID, MemberRevision: m.Revision, Target: api.ControlTarget{Tool: "run_execution_flow", ID: d.ID, Option: "start", Revision: d.Revision}}
	return c
}

func (c *controlLab) set(t *testing.T, on bool) {
	t.Helper()
	p := c.policy
	p.Enabled = on
	in := api.ControlPolicyReview{Policy: p}
	if on {
		in.Proof = operatorProof()
	}
	v, err := c.ControlPolicyReview(c.manager, in)
	if err != nil {
		t.Fatal("policy", err)
	}
	grant, err := c.ControlPolicyApply(c.manager, api.ControlPolicyApply{Policy: p, Token: v.Token})
	if err != nil || grant.Active != on {
		t.Fatal("enable", on, err)
	}
	c.policy = grant.Policy
}

func (c *controlLab) submit(t *testing.T) api.ControlRecord {
	t.Helper()
	req := api.ControlRequest{Policy: c.policy, Key: rand.Text()}
	p, err := c.ControlRequest(c.owner, req)
	if err != nil || p.State != "pending" || !p.Own || p.CanReview || p.Result != "not_sent" {
		t.Fatal("propose", p, err)
	}
	if same, err := c.ControlRequest(c.owner, req); err != nil || same.ID != p.ID {
		t.Fatal("request replay", err)
	}
	req.Key = rand.Text()
	if _, err := c.ControlRequest(c.owner, req); !errors.Is(err, access.ErrConflict) {
		t.Fatal("pending bypass", err)
	}
	return p
}

func controlDecision(p api.ControlRecord, action string) api.AssistantDecisionReview {
	in := api.AssistantDecisionReview{Decision: api.AssistantDecision{ID: p.ID, Action: action, Revision: p.Revision}}
	if action == "approve" || action == "execute" && p.Policy.Target.Tool != "run_execution_flow" {
		in.Proof = operatorProof()
	}
	return in
}

func (c *controlLab) proof(t *testing.T, a context.Context, p api.ControlRecord, action string) api.AssistantDecisionApply {
	t.Helper()
	d := controlDecision(p, action)
	ticket, err := c.ControlDecisionReview(a, d)
	if err != nil {
		t.Fatal("review", action, err)
	}
	return api.AssistantDecisionApply{Decision: d.Decision, Token: ticket.Token}
}

func (c *controlLab) decide(t *testing.T, a context.Context, p api.ControlRecord, action string) api.ControlRecord {
	t.Helper()
	out, err := c.ControlDecisionApply(a, c.proof(t, a, p, action))
	if err != nil {
		t.Fatal("apply", action, err)
	}
	return out
}

func TestAssistantControlledRun(t *testing.T) {
	c := controlFlow(t)
	if list, err := c.AssistantControls(c.manager); err != nil || len(list.Tools) != 1 || len(list.Grants) != 0 {
		t.Fatal("initial", list, err)
	}
	if _, err := c.ControlRequest(c.owner, api.ControlRequest{Key: rand.Text(), Policy: c.policy}); err == nil {
		t.Fatal("tool enabled by default")
	}
	c.set(t, true)
	if list, err := c.AssistantControls(c.owner); err != nil || len(list.Grants) != 1 || len(list.Members) != 0 || !list.Grants[0].Active {
		t.Fatal("policy projection", list, err)
	}
	p := c.submit(t)
	if p.Impact.Steps != len(graphExample().Nodes) || p.Impact.Published != 1 {
		t.Fatal("impact", p)
	}
	for _, who := range []context.Context{c.manager, c.owner} {
		if _, err := c.ControlDecisionReview(who, controlDecision(p, "approve")); err == nil {
			t.Fatal("self-approval or manager approval")
		}
	}
	if _, err := c.ControlDecisionReview(c.owner, controlDecision(p, "execute")); err == nil {
		t.Fatal("missing approval")
	}
	list, err := c.ControlHistory(c.reviewer, api.ControlQuery{})
	if err != nil || len(list.Items) != 1 || !list.Items[0].CanReview {
		t.Fatal("review list", list, err)
	}
	p = c.decide(t, c.reviewer, p, "approve")
	if _, err := c.ControlDecisionReview(c.reviewer, controlDecision(p, "execute")); err == nil {
		t.Fatal("reviewer executed")
	}
	req := c.proof(t, c.owner, p, "execute")
	var wg sync.WaitGroup
	ids := make(chan string, 3)
	for range 3 {
		wg.Go(func() {
			r, err := c.ControlDecisionApply(c.owner, req)
			if err != nil || r.State != "admitted" || r.Result != "success" || r.RunID == "" {
				t.Error("apply result", r, err)
			}
			ids <- r.RunID
		})
	}
	wg.Wait()
	close(ids)
	stored, err := c.ControlReceipt(c.owner, api.ControlRef{ID: p.ID})
	if err != nil || stored.Result != "success" {
		t.Fatal("receipt", stored, err)
	}
	for id := range ids {
		if id != stored.RunID {
			t.Fatal("duplicate operation", id)
		}
	}
	var count int
	if err := c.db.Read().QueryRow("SELECT count(*) FROM engine_runs WHERE graph_id=? AND cause=? AND source='MANUAL'", p.Policy.Target.ID, p.ID).Scan(&count); err != nil || count != 1 {
		t.Fatal("missing or duplicate run", count, err)
	}
	checkAIConsumption(t, c.roleLab, "ai.control.execute", 1, 0)
	c.activate(t, "ai", false)
	if _, err := c.ControlReceipt(c.owner, api.ControlRef{ID: p.ID}); err == nil {
		t.Fatal("disabled AI")
	}
	c.activate(t, "ai", true)
	if again, err := c.ControlReceipt(c.owner, api.ControlRef{ID: p.ID}); err != nil || again.RunID != stored.RunID {
		t.Fatal("lost receipt", err)
	}
	if after, err := c.AssistantControls(c.owner); err != nil || len(after.Grants) != 0 {
		t.Fatal("policy self resumed", after, err)
	}
}

func TestAssistantExcludedTools(t *testing.T) {
	c := controlFlow(t)
	policy := c.policy
	policy.Enabled = true
	ticket, err := c.ControlPolicyReview(c.manager, api.ControlPolicyReview{Policy: policy, Proof: operatorProof()})
	if err != nil {
		t.Fatal(err)
	}
	tools := []string{"initialize_component", "publish_source_branch", "open_pull_request", "manage_image"}
	for _, tool := range tools {
		other := policy
		other.Target.Tool = tool
		if _, err := c.ControlPolicyPreview(c.manager, other); err == nil {
			t.Fatal("preview offered excluded tool", tool)
		}
		if _, err := c.ControlPolicyApply(c.manager, api.ControlPolicyApply{Policy: other, Token: ticket.Token}); err == nil {
			t.Fatal("reused graph authorization for excluded tool", tool)
		}
	}
	grant, err := c.ControlPolicyApply(c.manager, api.ControlPolicyApply{Policy: policy, Token: ticket.Token})
	if err != nil || !grant.Active {
		t.Fatal("graph authorization lost", err)
	}
	for _, tool := range tools {
		other := grant.Policy
		other.Target.Tool = tool
		if _, err := c.ControlRequest(c.owner, api.ControlRequest{Policy: other, Key: rand.Text()}); err == nil {
			t.Fatal("accepted excluded proposal", tool)
		}
	}
	if got, err := c.AssistantControls(c.manager); err != nil || len(got.Grants) != 1 || got.Grants[0].Policy.Target.Tool != policy.Target.Tool {
		t.Fatal("unrelated policy changed", err)
	}
}

func TestAssistantControlBoundaries(t *testing.T) {
	c := controlFlow(t)
	for _, tool := range []string{"initialize_component", "publish_source_branch", "open_pull_request", "manage_image", "graph.save_draft", "shell", ""} {
		p := c.policy
		p.Enabled, p.Target.Tool = true, tool
		if _, err := c.ControlPolicyReview(c.manager, api.ControlPolicyReview{Policy: p, Proof: operatorProof()}); err == nil {
			t.Fatal("unexpected tool", tool)
		}
	}
	r, _, _ := c.operator(t, "reader", "ai.use", "ai.request", "engine.read")
	p := c.policy
	p.Enabled, p.MemberID, p.MemberRevision = true, r.ID, r.Revision
	if _, err := c.ControlPolicyReview(c.manager, api.ControlPolicyReview{Policy: p, Proof: operatorProof()}); err == nil {
		t.Fatal("policy granted missing business right")
	}
	c.set(t, true)
	rec := c.submit(t)
	if got := c.decide(t, c.reviewer, rec, "reject"); got.State != "rejected" {
		t.Fatal(got)
	}
	rec = c.submit(t)
	if got := c.decide(t, c.owner, rec, "withdraw"); got.State != "revoked" {
		t.Fatal(got)
	}
	rec = c.submit(t)
	c.now = c.now.Add(10 * time.Minute)
	if _, err := c.ControlDecisionReview(c.reviewer, controlDecision(rec, "approve")); err == nil {
		t.Fatal("expired")
	}
	rec = c.decide(t, c.reviewer, c.submit(t), "approve")
	verify := c.proof(t, c.owner, rec, "execute")
	c.set(t, false)
	if _, err := c.ControlDecisionApply(c.owner, verify); err == nil {
		t.Fatal("disabled policy executed")
	}
	got, err := c.ControlReceipt(c.owner, api.ControlRef{ID: rec.ID})
	if err != nil || got.State != "revoked" || got.RunID != "" {
		t.Fatal("revocation", got, err)
	}
	c.set(t, true)
	rec = c.decide(t, c.reviewer, c.submit(t), "approve")
	verify = c.proof(t, c.owner, rec, "execute")
	if err := c.s.Withdraw(c.admin, api.Withdrawal{ID: c.reviewGrant.ID, Revision: c.reviewGrant.Revision}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ControlDecisionApply(c.owner, verify); err == nil {
		t.Fatal("reviewer lost access")
	}
}

func TestAssistantControlGraphChanged(t *testing.T) {
	c := controlFlow(t)
	c.set(t, true)
	r := c.decide(t, c.reviewer, c.submit(t), "approve")
	ticket := c.proof(t, c.owner, r, "execute")
	p := c.policy
	d := graphExample()
	d.Nodes[0].Sources = []string{}
	changed, err := c.graphs.Save(c.owner, api.SaveGraph{ID: p.Target.ID, Revision: p.Target.Revision, Name: "暂停", Draft: d})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.ControlDecisionApply(c.owner, ticket); err == nil {
		t.Fatal("accepted changed graph")
	}
	p.Target.Revision = changed.Revision
	if _, err = c.ControlPolicyReview(c.manager, api.ControlPolicyReview{Policy: p, Proof: operatorProof()}); err == nil {
		t.Fatal("paused entry accepted")
	}
}

func TestAssistantControlHostReceipts(t *testing.T) {
	o := operations(t, ai.Bundle)
	o.svc.Commands = []string{"uptime", "kernel", "disk", "administrator_extension"}
	c := &controlLab{roleLab: o.roleLab, Service: &assistant.Service{Runtime: o.runtime(), Commands: o.svc}}
	_, c.manager, _ = o.operator(t, "policyowner", "ai.use", "ai.configure", "nodes.read", "ops.read")
	m, who, _ := o.operator(t, "proposer", "ai.use", "ai.request", "nodes.read", "ops.read", "ops.command", "ssh.read", "ssh.use", "vault.use")
	c.owner = who
	_, c.reviewer, _ = o.operator(t, "revaudit", "ai.use", "ai.review", "nodes.read", "ops.read")
	requireIdentity := func(r api.ControlRecord) {
		t.Helper()
		d := controlDecision(r, "execute").Decision
		if v, err := c.ControlDecisionPreview(c.owner, d); err != nil || !v.RequiresProof || v.Record.Impact != r.Impact {
			t.Fatal("wrong dispatch preview", r.Policy.Target.Tool, err)
		}
		if _, err := c.ControlDecisionReview(c.owner, api.AssistantDecisionReview{Decision: d}); err == nil {
			t.Fatal("host dispatch without proof", r.Policy.Target.Tool)
		}
	}
	id := rand.Text()
	c.policy = api.ControlPolicy{MemberID: m.ID, MemberRevision: m.Revision, Target: api.ControlTarget{Tool: "inspect_servers", ID: id, Revision: 1, Option: "uptime"}}
	c.set(t, true)
	proposal := c.submit(t)
	checkReview(t, c.ControlReviews, c.reviewer, proposal.ID, "inspect_servers", true, true)
	rec := c.decide(t, c.reviewer, proposal, "approve")
	requireIdentity(rec)
	ticket := c.proof(t, c.owner, rec, "execute")
	o.version++
	if _, err := c.ControlDecisionPreview(c.owner, ticket.Decision); err == nil {
		t.Fatal("asked for identity proof after credential change")
	}
	if _, err := c.ControlDecisionApply(c.owner, ticket); err == nil {
		t.Fatal("used changed credential")
	}
	c.decide(t, c.owner, rec, "withdraw")
	rec = c.decide(t, c.reviewer, c.submit(t), "approve")
	if rec.Impact.CredentialVersion != o.version {
		t.Fatal("wrong version")
	}
	rec = c.decide(t, c.owner, rec, "execute")
	if rec.Result != "running" || len(o.calls) != 0 {
		t.Fatal("synchronous connection", rec)
	}
	o.worker.Cycle(t.Context())
	got, err := c.ControlReceipt(c.reviewer, api.ControlRef{ID: rec.ID})
	if err != nil || got.RunID != rec.RunID || got.Result != "success" || len(o.calls) != 1 {
		t.Fatal("inspection", got, err, o.calls)
	}
	raw, _ := json.Marshal(got)
	if strings.Contains(string(raw), "token=") || strings.Contains(string(raw), "host-"+id) {
		t.Fatal("private output leaked")
	}
	// A host may become protected after review. Its trusted fingerprint
	// applies across aliases and spaces, including a pending AI approval.
	restricted := c.decide(t, c.reviewer, c.submit(t), "approve")
	before := c.proof(t, c.owner, restricted, "execute")
	o.protectProduction("host-" + id)
	if _, err := c.ControlDecisionApply(c.owner, before); err == nil {
		t.Fatal("executed approved inspection after production protection")
	}
	c.decide(t, c.owner, restricted, "withdraw")
	if _, err := c.ControlRequest(c.owner, api.ControlRequest{Key: rand.Text(), Policy: c.policy}); err == nil {
		t.Fatal("proposed production inspection under an alias")
	}
	o.worker.Cycle(t.Context())
	if len(o.calls) != 1 {
		t.Fatal("contacted protected host")
	}
	o.svc.Protect = nil
	c.policy.Target.Tool = "execute_command"
	c.policy.Revision = 0
	for _, v := range []string{"administrator_extension", "uptime", "kernel;", "disk /", "restart", ""} {
		p := c.policy
		p.Target.Option = v
		if _, err := c.ControlPolicyReview(c.manager, api.ControlPolicyReview{Policy: p, Proof: operatorProof()}); err == nil {
			t.Fatal("unexpected command", v)
		}
	}
	c.policy.Target.Option = "disk"
	c.set(t, true)
	o.unknown = id
	proposal = c.submit(t)
	checkReview(t, c.ControlReviews, c.reviewer, proposal.ID, "execute_command", true, true)
	rec = c.decide(t, c.reviewer, proposal, "approve")
	requireIdentity(rec)
	req := c.proof(t, c.owner, rec, "execute")
	first, err := c.ControlDecisionApply(c.owner, req)
	if err != nil {
		t.Fatal(err)
	}
	o.worker.Cycle(t.Context())
	for range 2 {
		got, err = c.ControlReceipt(c.owner, api.ControlRef{ID: rec.ID})
		if err != nil || got.Result != "review" || got.RunID != first.RunID {
			t.Fatal("unknown receipt", got, err)
		}
		if _, err = c.ControlDecisionApply(c.owner, req); err != nil {
			t.Fatal(err)
		}
		o.worker.Cycle(t.Context())
	}
	if len(o.calls) != 2 {
		t.Fatal("unknown command repeated", o.calls)
	}
	checkAIConsumption(t, c.roleLab, "ai.control.execute", 0, 2)
	if _, err = c.ControlRequest(c.owner, api.ControlRequest{Key: rand.Text(), Policy: c.policy}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("bypassed unknown", err)
	}
}

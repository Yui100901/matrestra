package host

import (
	"errors"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestRuleDefinitionsAndChangingImpact(t *testing.T) {
	h := automationLab(t)
	s, ctx := h.svc, h.operatorCtx
	ref, spec := h.draft(t, "CRON", "API")
	spec.Cron, spec.Zone = "* * * * *", "UTC"
	change := api.RuleChange{Action: "publish", Spec: spec}
	req := api.RuleApply{Change: change, RequestID: "a413715a-5288-4f1d-8997-82c5afd19638"}
	_, reader, _ := h.operator(t, "readonly", "engine.read")
	if _, err := s.RuleApply(reader, req); !errors.Is(err, access.ErrDenied) {
		t.Fatal("unauthorized creation", err)
	}
	rule, err := s.RuleApply(ctx, req)
	if err != nil || rule.Enabled || rule.NextAt != 0 || rule.ID == "" {
		t.Fatal("definition", rule, err)
	}
	if _, err := s.RuleApply(ctx, req); !errors.Is(err, access.ErrConflict) {
		t.Fatal("duplicate creation", err)
	}
	change.RuleRef = rule.RuleRef
	change.Spec.CooldownSeconds = 3
	rule, err = s.RuleApply(ctx, api.RuleApply{Change: change})
	if err != nil || rule.Enabled || rule.NextAt != 0 || rule.Revision != 2 {
		t.Fatal("edit", rule, err)
	}
	if _, err := s.RuleApply(ctx, api.RuleApply{Change: change}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale edit", err)
	}
	if runs, err := s.History(ctx, ref); err != nil || len(runs) != 0 {
		t.Fatal("started on save", err)
	}
	if data, err := s.Rules(ctx, ref); err != nil || len(data.History) != 0 || len(data.Rules) != 1 {
		t.Fatal("delivered on save", err)
	}
	enable := api.RuleChange{RuleRef: rule.RuleRef, Action: "enable"}
	impact, err := s.RulePreview(ctx, enable)
	if err != nil || impact.Verification || !impact.Confirmation {
		t.Fatal("pure computation", impact, err)
	}
	ticket, err := s.RuleReview(ctx, api.RuleReview{Change: enable})
	if err != nil {
		t.Fatal("confirmation", err)
	}
	// A previously local schedule now fans out into a second graph.
	_, subscriber := h.draft(t, "UPSTREAM")
	subscriber.Upstream = ref
	h.enable(t, subscriber)
	if _, err := s.RuleApply(ctx, api.RuleApply{Change: enable, Token: ticket.Token}); err == nil {
		t.Fatal("stale confirmation enabled downstream")
	}
	impact, err = s.RulePreview(ctx, enable)
	if err != nil || !impact.Verification {
		t.Fatal("downstream", impact, err)
	}
	if _, err := s.RuleReview(ctx, api.RuleReview{Change: enable}); err == nil {
		t.Fatal("automation without proof")
	}
	enabled := h.change(t, enable)
	change.RuleRef = enabled.RuleRef
	if _, err := s.RuleApply(ctx, api.RuleApply{Change: change}); err == nil {
		t.Fatal("silent disable")
	}
	if replacement := h.change(t, change); replacement.Enabled || replacement.NextAt != 0 {
		t.Fatal("replacement still live")
	}
	var count int
	if err := h.db.Read().QueryRowContext(ctx, "SELECT count(*) FROM audit_records WHERE space_id=? AND subject=? AND action='engine.rule_publish' AND target=? AND outcome='ok'", h.space, h.binding.MemberID, rule.ID).Scan(&count); err != nil || count != 3 {
		t.Fatal("audit", count, err)
	}
}

func TestRuleAutomaticChildRequiresProof(t *testing.T) {
	h := automationLab(t)
	s, ctx := h.svc, h.operatorCtx
	child, spec := h.draft(t, "FLOW_CALL")
	call := api.GraphNode{ID: "child", Type: "engine.call", Version: 1, Inputs: []api.GraphInput{{Name: "graph", Value: &child.ID}, {Name: "entry", Value: &spec.Entry}}}
	d := graphSequence(call)
	d.Nodes[0].Sources = []string{"CRON", "API"}
	parent := publishGraph(t, s, ctx, d)
	cron := api.RuleSpec{GraphID: parent.ID, Version: parent.Version, Entry: "entry", Source: "CRON", Cron: "* * * * *", Zone: "UTC"}
	rule, err := s.RuleApply(ctx, api.RuleApply{Change: api.RuleChange{Action: "publish", Spec: cron}})
	if err != nil || rule.Enabled {
		t.Fatal("save automatic definition", err)
	}
	enable := api.RuleChange{RuleRef: rule.RuleRef, Action: "enable"}
	forged := enable
	forged.Spec.Source = "API"
	if _, err := s.RuleReview(ctx, api.RuleReview{Change: forged}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("caller supplied source", err)
	}
	if _, err := s.RuleReview(ctx, api.RuleReview{Change: enable}); err == nil {
		t.Fatal("external execution without proof")
	}
	ticket, err := s.RuleReview(ctx, api.RuleReview{Change: enable, Proof: operatorProof()})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.s.Withdraw(h.admin, withdraw(h.binding)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RuleApply(ctx, api.RuleApply{Change: enable, Token: ticket.Token}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("enabled after revocation", err)
	}
}

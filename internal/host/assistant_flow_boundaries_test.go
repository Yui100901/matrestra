package host

import (
	"errors"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func TestAssistantControlFlowRestrictions(t *testing.T) {
	c := controlFlow(t)
	sequence := func(node api.GraphNode) api.GraphDraft {
		g := graphSequence(node)
		g.Nodes[0].ID, g.Edges[0].From = "start", "start"
		return g
	}
	seconds := "10"
	wait := sequence(api.GraphNode{ID: "later", Type: "engine.wait", Version: 1,
		Inputs: []api.GraphInput{{Name: "seconds", Value: &seconds}}})
	call := sequence(api.GraphNode{ID: "child", Type: "engine.call", Version: 1,
		Inputs: []api.GraphInput{{Name: "graph", Value: &c.policy.Target.ID}, {Name: "entry", Value: &c.policy.Target.Option}}})
	credential := graphExample()
	n := "2"
	credential.Nodes[0].Parameters[0].Default = &n
	credential.Nodes[0].Parameters = append(credential.Nodes[0].Parameters, api.GraphPort{Name: "auth", Kind: "credential"})
	external := graphExample()
	external.Nodes[0].Sources = []string{"API"}
	for _, tc := range []struct {
		name  string
		draft api.GraphDraft
		want  error
	}{
		{"async", wait, access.ErrDenied},
		{"nested", call, access.ErrDenied},
		{"credential", credential, access.ErrDenied},
		{"missing-default", graphExample(), access.ErrInvalid},
		{"published-api", external, access.ErrDenied},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ref := publishGraph(t, c.graphs, c.owner, tc.draft)
			d, err := c.graphs.Detail(c.owner, ref)
			if err != nil {
				t.Fatal(err)
			}
			p := c.policy
			p.Enabled, p.Target.ID, p.Target.Revision = true, d.ID, d.Revision
			if tc.name == "published-api" {
				// A manual draft must not disguise a live API-only entry.
				saved, err := c.graphs.Save(c.owner, api.SaveGraph{ID: d.ID, Revision: d.Revision, Name: d.Name, Draft: graphExample()})
				if err != nil {
					t.Fatal(err)
				}
				p.Target.Revision = saved.Revision
			}
			ticket, err := c.ControlPolicyReview(c.manager, api.ControlPolicyReview{Policy: p, Proof: operatorProof()})
			if !errors.Is(err, tc.want) || ticket.Token != "" {
				t.Fatal("unsafe flow policy", err)
			}
			if runs, err := c.graphs.History(c.owner, ref); err != nil || len(runs) != 0 {
				t.Fatal("review changed run history", err)
			}
		})
	}
	if list, err := c.AssistantControls(c.manager); err != nil || len(list.Grants) != 0 {
		t.Fatal("unexpected flow grant", err)
	}
}

func TestAssistantControlFlowDoesNotTriggerUpstream(t *testing.T) {
	c := controlFlow(t)
	_, editor, _ := c.operator(t, "downstream", "engine.create", "engine.read", "engine.edit", "engine.publish", "engine.run", "engine.rules")
	h := &ruleLab{roleLab: c.roleLab, svc: c.graphs, operatorCtx: editor}
	parent := api.GraphRef{ID: c.policy.Target.ID, Version: 1}
	child, spec := h.draft(t, "UPSTREAM")
	spec.Upstream = parent
	rule := h.enable(t, spec)
	w := work.NewWorker(c.bus)
	c.graphs.Register(w)
	w.OnError = func(err error) { t.Error(err) }
	c.set(t, true)
	approved := c.decide(t, c.reviewer, c.submit(t), "approve")
	controlled := c.decide(t, c.owner, approved, "execute")
	if controlled.Result != "success" || controlled.RunID == "" {
		t.Fatal("expected an isolated successful run")
	}
	var queued int
	if err := c.db.Read().QueryRow("SELECT count(*) FROM engine_dispatch WHERE rule_id=?", rule.ID).Scan(&queued); err != nil || queued != 0 {
		t.Fatal("assistant queued unreviewed work", queued, err)
	}
	// The same graph and existing rule must continue to work outside AI.
	c.activate(t, "ai", false)
	ordinary, err := c.graphs.Start(c.owner, api.StartGraph{GraphRef: parent, Entry: "start", Key: "ordinary"})
	if err != nil || ordinary.Status != "success" || ordinary.ID == controlled.RunID {
		t.Fatal("ordinary manual run", err)
	}
	for range 4 {
		w.Cycle(editor)
	}
	children, err := c.graphs.History(editor, child)
	if err != nil || len(children) != 1 || children[0].Parent != ordinary.ID || children[0].Source != "UPSTREAM" {
		t.Fatal("unexpected downstream runs", children, err)
	}
}

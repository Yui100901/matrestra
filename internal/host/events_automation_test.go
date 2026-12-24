//go:build complete

package host

import (
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine"
	"github.com/Yui100901/matrestra/internal/modules/events"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/modules/projects"
	scope "github.com/Yui100901/matrestra/internal/modules/projects/contract"
)

func sensorLink(t *testing.T, h *sensorLab, field, purpose string) api.ProjectUse {
	t.Helper()
	_, manager, _ := h.operator(t, "linker", "projects.read", "projects.manage", "projects.create", "projects.link", "catalog.read")
	ph := &projectLab{roleLab: h.roleLab, service: projectService(h.runtime()), ctx: manager}
	c := ph.workspace(t, "机房")
	c.Target, c.TargetRevision, c.Fields = h.node.ID, h.node.Revision, []string{field}
	p := ph.changeProject(t, c)
	d, err := ph.service.Detail(manager, api.ProjectRef{ID: p.ID})
	if err != nil || len(d.References) != 1 {
		t.Fatal(d, err)
	}
	return api.ProjectUse{ProjectID: p.ID, Environment: c.Environment, Target: c.Target, TargetRevision: c.TargetRevision, Reference: d.References[0].ID, Field: field, Entry: c.Entry, Capability: h.node.Version, Purpose: purpose}
}

func TestHTTPSObservationTriggersLinkedRule(t *testing.T) {
	h := sensorFixture(t, events.Bundle, projects.Bundle, engine.Bundle)
	s := eventService(h.runtime())
	watch(t, h, s)
	use := sensorLink(t, h, "property.temperature", "AUTOMATE")
	actor, ctx, _ := h.operator(t, "consumer", "catalog.read", "engine.create", "engine.read", "engine.publish", "engine.run", "engine.rules", "telemetry.read")
	grant := h.bind(t, actor, h.create(t, "sensorfeed", "events.read", "events.subscribe"), nodes.Scope(h.node))
	h.bind(t, actor, h.create(t, "automation", "projects.automate", "projects.subscribe"), scope.Reference(use.ProjectID, use.Environment, use.Target, use.Reference))
	init := startup{ports: &featurePorts{}}
	g := graphService(t, h.roleLab)
	attachEventRules(s, init)
	attachRules(g, init)
	draft := api.GraphDraft{Nodes: []api.GraphNode{{ID: "panel", Type: "engine.start", Version: 1, Sources: []string{"RESOURCE_EVENT"}}, {ID: "end", Type: "engine.end", Version: 1}}, Edges: []api.GraphEdge{{From: "panel", To: "end"}}}
	ref := publishGraph(t, g, ctx, draft)
	spec := api.RuleSpec{GraphID: ref.ID, Version: 1, Entry: "panel", Source: "RESOURCE_EVENT", Project: use, Issuer: "events", MaxAgeSeconds: 120, Event: "sustained"}
	(&ruleLab{roleLab: h.roleLab, operatorCtx: ctx, svc: g}).enable(t, spec)
	w := eventWorker(t, h, s)
	g.Register(w)
	check := func(want int) {
		t.Helper()
		for i := 0; i < 4; i++ {
			w.Cycle(t.Context())
		}
		got, err := g.History(ctx, ref)
		if err != nil || len(got) != want || want > 0 && (got[0].Source != "RESOURCE_EVENT" || got[0].Status != "success") {
			t.Fatal(got, err)
		}
	}
	v := h.value("temperature", "32", 1)
	v.Retained = true
	h.report(t, v, "history")
	h.advance(time.Minute)
	check(0)
	high := h.value("temperature", "31", 2)
	h.report(t, high, "current")
	h.advance(time.Minute)
	check(1)
	check(1)
	h.report(t, h.value("temperature", "27", 3), "current")
	h.advance(time.Second)
	h.report(t, h.value("temperature", "31", 4), "current")
	h.advance(time.Minute)
	w.Cycle(t.Context()) // Timer persisted a second alarm, delivery has not run.
	h.report(t, h.value("temperature", "27", 5), "current")
	check(1)
	h.advance(time.Second)
	h.report(t, h.value("temperature", "31", 6), "current")
	h.advance(time.Minute)
	w.Cycle(t.Context())
	if err := h.s.Withdraw(h.admin, withdraw(grant)); err != nil {
		t.Fatal(err)
	}
	check(1)
}

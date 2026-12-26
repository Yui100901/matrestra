package host

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine"
	graphs "github.com/Yui100901/matrestra/internal/modules/engine/app"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

type ruleLab struct {
	*roleLab
	operatorCtx context.Context
	binding     api.Binding
	svc         *graphs.Service
	space       string
}

func automationLab(t *testing.T) *ruleLab {
	t.Helper()
	h := featureFixture(t, engine.Bundle)
	_, ctx, grant := h.operator(t, "trigger", "engine.create", "engine.read", "engine.edit", "engine.publish", "engine.run", "engine.invoke", "engine.rules")
	x := &ruleLab{roleLab: h, operatorCtx: ctx, binding: grant, svc: graphService(t, h)}
	if err := x.svc.Run(ctx, "engine.example", "", func(_ context.Context, _ *sql.Tx, a access.Subject) error { x.space = a.Space; return nil }); err != nil {
		t.Fatal(err)
	}
	return x
}

func (h *ruleLab) change(t *testing.T, c api.RuleChange) api.GraphRule {
	t.Helper()
	impact, err := h.svc.RulePreview(h.operatorCtx, c)
	account, meErr := h.s.Me(h.operatorCtx)
	if err != nil || meErr != nil || impact.Member != account.Member.ID {
		t.Fatal("rule impact", impact, err, meErr)
	}
	var proof api.Proof
	if impact.Verification {
		proof = operatorProof()
	}
	if impact.Confirmation {
		if _, err := h.svc.RuleApply(h.operatorCtx, api.RuleApply{Change: c}); err == nil {
			t.Fatal("missing rule consent", c.Action)
		}
	}
	ticket, err := h.svc.RuleReview(h.operatorCtx, api.RuleReview{Change: c, Proof: proof})
	if err != nil {
		t.Fatal(c.Action, err)
	}
	r, err := h.svc.RuleApply(h.operatorCtx, api.RuleApply{Change: c, Token: ticket.Token})
	if err != nil {
		t.Fatal(c.Action, err)
	}
	return r
}
func (h *ruleLab) enable(t *testing.T, v api.RuleSpec) api.GraphRule {
	t.Helper()
	r := h.change(t, api.RuleChange{Action: "publish", Spec: v})
	if r.Enabled {
		t.Fatal("publish enabled a rule")
	}
	return h.change(t, api.RuleChange{Action: "enable", RuleRef: r.RuleRef})
}
func (h *ruleLab) draft(t *testing.T, sources ...string) (api.GraphRef, api.RuleSpec) {
	t.Helper()
	d := graphExample()
	d.Nodes[0].Sources = sources
	ref := publishGraph(t, h.svc, h.operatorCtx, d)
	return ref, api.RuleSpec{GraphID: ref.ID, Version: ref.Version, Entry: "start", Source: sources[0], Inputs: []api.GraphValue{{Name: "n", Value: "1"}}}
}

func TestEventRuleRequiresRealSource(t *testing.T) {
	h := automationLab(t)
	ctx := h.operatorCtx
	s := h.svc
	ref, v := h.draft(t, "RESOURCE_EVENT")
	v.Project = api.ProjectUse{ProjectID: "plant", Reference: "source", Environment: "qa", Purpose: "AUTOMATE", Target: "meter", TargetRevision: 1, Entry: v.Entry, Capability: 2, Field: "temperature"}
	v.Issuer, v.Event, v.MaxAgeSeconds, v.CooldownSeconds = "provider", "sustained", 60, 10
	if trial, err := s.Trial(ctx, v); err != nil || trial.Allowed || trial.Reason != "unavailable" {
		t.Fatal("provider absent", trial, err)
	}
	grant := true
	s.Automation = func(_ context.Context, _ *sql.Tx, a access.Subject, in api.ProjectUse) error {
		if !grant || a.Space != h.space || in.Target != "meter" || in.Purpose != "AUTOMATE" && in.Purpose != "SUBSCRIBE" {
			return access.ErrDenied
		}
		return nil
	}
	trial, err := s.Trial(ctx, v)
	if err != nil || !trial.Allowed {
		t.Fatal("trial", err, trial)
	}
	r := h.enable(t, v)
	sample := contract.Sample{Signal: contract.Signal{Rule: r.RuleRef, Space: h.space, Issuer: v.Issuer, At: h.now.UnixMilli(), ID: "first"}, Event: "sustained", Resource: v.Project, Quality: "good"}
	if _, err := s.Start(ctx, api.StartGraph{GraphRef: ref, Entry: v.Entry, Key: "copied", Inputs: v.Inputs}); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("manual", err)
	}
	if out, err := s.Invoke(ctx, api.RuleInvoke{RuleRef: r.RuleRef, Key: "fake", Inputs: v.Inputs}); err != nil || out.Reason != "source" {
		t.Fatal("API", out, err)
	}
	post := func(sample contract.Sample, want string) string {
		t.Helper()
		var out api.RuleOutcome
		err := s.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
			var err error
			out, err = s.ResourceEvent(ctx, tx, sample)
			return err
		})
		if err != nil || out.Reason != want {
			t.Fatal(want, out, err)
		}
		return out.RunID
	}
	for i, want := range []string{"age", "quality", "quality", "quality", "source", "resource", "resource", "revision"} {
		bad := sample
		switch i {
		case 0:
			bad.At -= 61000
		case 1:
			bad.Replay = true
		case 2:
			bad.Retained = true
		case 3:
			bad.Quality = "bad"
		case 4:
			bad.Issuer = "forged"
		case 5:
			bad.Resource.Field = "other"
		case 6:
			bad.Event = "recovery"
		case 7:
			bad.Rule.Revision--
		}
		post(bad, want)
	}
	if list, err := s.History(ctx, ref); err != nil || len(list) != 0 {
		t.Fatal("side effects", list, err)
	}
	run := post(sample, "started")
	if run == "" || run != post(sample, "duplicate") {
		t.Fatal("deduplication")
	}
	sample.ID = "second"
	post(sample, "cooldown")
	h.now = h.now.Add(11 * time.Second)
	grant = false
	post(sample, "denied")
	grant = true
	post(sample, "started")
	rules, err := s.Rules(ctx, ref)
	if err != nil || len(rules.History) < 14 || len(rules.Rules) != 1 {
		t.Fatal("history", err, len(rules.History))
	}
	h.change(t, api.RuleChange{Action: "disable", RuleRef: r.RuleRef})
	post(sample, "disabled")
}

func TestCronAndUpstreamAreBoundToVersion(t *testing.T) {
	h := automationLab(t)
	s, ctx := h.svc, h.operatorCtx
	parent, cron := h.draft(t, "CRON")
	cron.Cron, cron.Zone = "* * * * *", "Asia/Shanghai"
	if out, err := s.Trial(ctx, cron); err != nil || !out.Allowed || out.NextAt <= h.now.UnixMilli() {
		t.Fatal("cron", out, err)
	}
	scheduled := h.enable(t, cron)
	week, err := s.Week(ctx, api.WeekQuery{Day: "2026-11-01", Zone: "UTC"})
	if err != nil || len(week.Items) != 1 || week.Items[0].ID != scheduled.ID || week.Items[0].Parent != parent.ID || len(week.Items[0].Starts) != 7*24*60 || len(week.Items[0].Targets) != 0 {
		t.Fatal("cron week", len(week.Items), err)
	}
	if records, err := s.History(ctx, parent); err != nil || len(records) != 0 {
		t.Fatal("calendar started a run", err)
	}
	child, upstream := h.draft(t, "UPSTREAM")
	upstream.Upstream = parent
	r := h.enable(t, upstream)
	w := work.NewWorker(h.bus)
	s.Register(w)
	w.OnError = func(err error) { t.Fatal(err) }
	w.Cycle(ctx)
	h.now = time.UnixMilli(scheduled.NextAt).Add(10 * time.Second)
	for range 5 {
		w.Cycle(ctx)
	}
	runs, err := s.History(ctx, parent)
	if err != nil || len(runs) != 1 || runs[0].Source != "CRON" {
		t.Fatal(runs, err)
	}
	children, err := s.History(ctx, child)
	if err != nil || len(children) != 1 || children[0].Source != "UPSTREAM" || children[0].Parent != runs[0].ID || children[0].Cause != runs[0].Cause {
		t.Fatal(children, err)
	}
	h.now = h.now.Add(time.Minute)
	w.Cycle(ctx)
	h.change(t, api.RuleChange{Action: "disable", RuleRef: r.RuleRef})
	w.Cycle(ctx)
	if children, err = s.History(ctx, child); err != nil || len(children) != 1 {
		t.Fatal("delayed delivery", err, children)
	}
	h.now = h.now.Add(3 * time.Hour)
	w.Cycle(ctx)
	if runs, err = s.History(ctx, parent); err != nil || len(runs) != 2 {
		t.Fatal("missed wake replayed", runs, err)
	}
}

func TestRuleInvocationRevocationAndRepublish(t *testing.T) {
	h := automationLab(t)
	s, ctx := h.svc, h.operatorCtx
	ref, v := h.draft(t, "API", "WEBHOOK", "APP")
	v.Inputs = []api.GraphValue{}
	r := h.enable(t, v)
	in := api.RuleInvoke{RuleRef: r.RuleRef, Key: "api1", Inputs: []api.GraphValue{{Name: "n", Value: "0"}}}
	_, unauthorized, _ := h.operator(t, "manual", "engine.read", "engine.run")
	if _, err := s.Invoke(unauthorized, in); !errors.Is(err, access.ErrDenied) {
		t.Fatal(err)
	}
	ok, err := s.Invoke(ctx, in)
	if err != nil || ok.Reason != "started" {
		t.Fatal(ok, err)
	}
	in.Inputs[0].Value = "2"
	if out, err := s.Invoke(ctx, in); err != nil || out.Reason != "key_conflict" {
		t.Fatal(out, err)
	}
	v.Inputs = in.Inputs
	v.Issuer = "integration"
	v.MaxAgeSeconds = 30
	for _, source := range []string{"APP", "WEBHOOK"} {
		v.Source = source
		bound := h.enable(t, v)
		signal := contract.Signal{Rule: bound.RuleRef, Space: h.space, ID: "item", Issuer: v.Issuer, At: h.now.UnixMilli()}
		receive, wrong := s.Application, s.Webhook
		if source == "WEBHOOK" {
			receive, wrong = wrong, receive
		}
		if err := s.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
			if o, err := wrong(ctx, tx, signal); err != nil || o.Reason != "source" {
				t.Error("wrong provider", o, err)
			}
			o, err := receive(ctx, tx, signal)
			if err != nil || o.Reason != "started" {
				t.Errorf("receive %s %v %v", source, o, err)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	d := graphExample()
	d.Nodes[0].Sources = []string{}
	next := api.SaveGraph{ID: ref.ID, Revision: 1, Name: "暂停", Draft: d}
	saved, err := s.Save(ctx, next)
	if err != nil {
		t.Fatal(err)
	}
	next.Revision = saved.Revision
	preview, err := s.Preview(ctx, next)
	if err != nil || preview.Plan == nil {
		t.Fatal(err, preview.Issues)
	}
	if _, err = s.Publish(ctx, api.PublishGraph{ID: ref.ID, Revision: saved.Revision, Digest: preview.Plan.Digest}); err != nil {
		t.Fatal(err)
	}
	in.Key = "later"
	if out, err := s.Invoke(ctx, in); err != nil || out.Reason != "stale" {
		t.Fatal("stale rule", out, err)
	}
	if err := h.s.Withdraw(h.admin, withdraw(h.binding)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Invoke(ctx, in); !errors.Is(err, access.ErrDenied) {
		t.Fatal("revoked API", err)
	}
}

func TestFlowCallFreezesParentAndRule(t *testing.T) {
	h := automationLab(t)
	s, ctx := h.svc, h.operatorCtx
	child, v := h.draft(t, "FLOW_CALL")
	call := api.GraphNode{ID: "call", Version: 1, Type: "engine.call", Inputs: []api.GraphInput{{Name: "graph", Value: &child.ID}, {Name: "entry", Value: &v.Entry}}}
	parent := publishGraph(t, s, ctx, graphSequence(call))
	v.Upstream = parent
	r := h.enable(t, v)
	w := work.NewWorker(h.bus)
	s.Register(w)
	w.OnError = func(err error) { t.Fatal(err) }
	start := func(key string) api.GraphRun {
		out, err := s.Start(ctx, api.StartGraph{GraphRef: parent, Entry: "entry", Key: key})
		if err != nil || out.Status != "running" {
			t.Fatal(out, err)
		}
		return out
	}
	first := start("one")
	w.Cycle(ctx)
	runs, err := s.History(ctx, child)
	if err != nil || len(runs) != 1 || runs[0].Parent != first.ID || runs[0].Cause != first.Cause || runs[0].Source != "FLOW_CALL" {
		t.Fatal(runs, err)
	}
	second := start("two")
	h.change(t, api.RuleChange{Action: "disable", RuleRef: r.RuleRef})
	w.Cycle(ctx)
	progress, err := s.Progress(ctx, api.RunRef{ID: second.ID})
	if err != nil || progress.Run.Status != "failed" {
		t.Fatal(progress, err)
	}
	if runs, err = s.History(ctx, child); err != nil || len(runs) != 1 {
		t.Fatal(runs, err)
	}
}

func TestResourceEventLiveProjectReference(t *testing.T) {
	h := newProjectLab(t, engine.Bundle)
	use := h.attachResource(t, "能源管理")
	use.Purpose, use.Field = "AUTOMATE", "property.a"
	member, ctx, _ := h.operator(t, "caller", "catalog.read", "engine.create", "engine.read", "engine.publish", "engine.run", "engine.rules")
	sc := projects.Reference(use.ProjectID, use.Environment, use.Target, use.Reference)
	h.bind(t, member, h.create(t, "automate", "projects.automate"), sc)
	s := graphService(t, h.roleLab)
	s.Automation = h.service.RequireUse
	d := api.GraphDraft{Nodes: []api.GraphNode{{ID: "panel", Type: "engine.start", Version: 1, Sources: []string{"RESOURCE_EVENT"}}, {ID: "end", Type: "engine.end", Version: 1}}, Edges: []api.GraphEdge{{From: "panel", To: "end"}}}
	ref := publishGraph(t, s, ctx, d)
	spec := api.RuleSpec{GraphID: ref.ID, Version: 1, Source: "RESOURCE_EVENT", Entry: "panel", Project: use, Issuer: "events", MaxAgeSeconds: 120, Event: "recovery"}
	out, err := s.Trial(ctx, spec)
	if err != nil || out.Reason != "denied" {
		t.Fatal("missing subscription", out, err)
	}
	grant := h.bind(t, member, h.create(t, "subscribe", "projects.subscribe"), sc)
	actor, err := h.s.Me(ctx)
	if err != nil {
		t.Fatal(err)
	}
	r := (&ruleLab{roleLab: h.roleLab, operatorCtx: ctx, svc: s}).enable(t, spec)
	send := func(id, want string) {
		t.Helper()
		v := contract.Sample{Signal: contract.Signal{Rule: r.RuleRef, Space: actor.Space.ID, Issuer: spec.Issuer, At: h.now.UnixMilli(), ID: id}, Quality: "good", Resource: use, Event: "recovery"}
		err := h.db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
			out, err := s.ResourceEvent(ctx, tx, v)
			if out.Reason != want {
				t.Errorf("unexpected outcome %v, expected %s", out, want)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	send("live", "started")
	if err := h.s.Withdraw(h.admin, withdraw(grant)); err != nil {
		t.Fatal(err)
	}
	send("revoked", "denied")
}

//go:build complete

package host

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/catalog"
	"github.com/Yui100901/matrestra/internal/modules/engine"
	graphs "github.com/Yui100901/matrestra/internal/modules/engine/app"
	"github.com/Yui100901/matrestra/internal/modules/events"
	"github.com/Yui100901/matrestra/internal/modules/https"
	"github.com/Yui100901/matrestra/internal/modules/identity"
	"github.com/Yui100901/matrestra/internal/modules/logs"
	stream "github.com/Yui100901/matrestra/internal/modules/logs/app"
	"github.com/Yui100901/matrestra/internal/modules/nodes"
	noderef "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/modules/notices"
	"github.com/Yui100901/matrestra/internal/modules/services"
	"github.com/Yui100901/matrestra/internal/modules/telemetry"
	"github.com/Yui100901/matrestra/internal/platform/work"
	"github.com/Yui100901/matrestra/sdk/terminal"
)

func signalDraft(spec api.StepSpec, values map[string]string) api.GraphDraft {
	node := api.GraphNode{ID: "check", Type: spec.Type, Version: spec.Version}
	for _, p := range spec.Inputs {
		if v, ok := values[p.Name]; ok {
			node.Inputs = append(node.Inputs, api.GraphInput{Name: p.Name, Value: &v})
		}
	}
	d := graphSequence(node)
	end := &d.Nodes[2]
	end.Outputs = spec.Outputs
	for _, o := range spec.Outputs {
		end.Inputs = append(end.Inputs, api.GraphInput{Name: o.Name, From: "check", Port: o.Name})
	}
	return d
}
func signalStart(t *testing.T, s *graphs.Service, ctx context.Context, ref api.GraphRef) api.RunRef {
	t.Helper()
	r, err := s.Start(ctx, api.StartGraph{GraphRef: ref, Entry: "entry", Key: rand.Text()})
	if err != nil || r.Status != "running" {
		t.Fatal(r, err)
	}
	return api.RunRef{ID: r.ID}
}
func signalResult(t *testing.T, s *graphs.Service, ctx context.Context, id api.RunRef) map[string]string {
	t.Helper()
	r, err := s.Progress(ctx, id)
	if err != nil || r.Run.Status != "success" || len(r.Attempts) != 1 || len(r.Steps[1].Outputs) != 0 {
		t.Fatal(r, err)
	}
	out := map[string]string{}
	for _, v := range r.Steps[2].Outputs {
		out[v.Name] = v.Value
	}
	return out
}
func TestGraphDeviceLogSignals(t *testing.T) {
	def := sensorDefinition()
	def.Schema.Events = append(def.Schema.Events, api.EventSpec{Key: "log", Fields: []api.FieldSpec{
		{Key: "level", Required: true, Type: "string", MaxLength: 10}, {Key: "message", Required: true, Type: "string", MaxLength: 300},
		{Key: "code", Type: "string", MaxLength: 24},
	}})
	h := sensorWithType(t, def, https.Bundle, func(t *testing.T, h *roleLab, _ api.DeviceResult) (terminal.Transport, func()) {
		send, _, _, stop := startChannel(t, h)
		return send, stop
	}, events.Bundle, notices.Bundle, services.Bundle, logs.Bundle, engine.Bundle)
	collector, owner, _ := h.operator(t, "collector", "logs.read", "logs.filter", "logs.collect", "logs.create", "logs.manage", "telemetry.events", "notices.read")
	notifyGrant := h.bind(t, collector, h.create(t, "receive-log", "events.read", "events.subscribe"), noderef.Scope(h.node))
	_, actor, _ := h.operator(t, "analysis", "engine.read", "engine.edit", "engine.create", "engine.publish", "engine.run", "logs.read", "logs.filter", "telemetry.events", "notices.read", "events.read", "events.subscribe")
	s := &stream.Service{Runtime: h.runtime(), Providers: map[string]stream.Adapter{"device": deviceLogs(h.runtime())}}
	save := func(v api.LogSource) api.LogSource {
		review, err := s.Review(owner, api.LogReview{Source: v})
		if err != nil {
			t.Fatal(err)
		}
		src, err := s.Apply(owner, api.LogApply{Source: v, Token: review.Token})
		if err != nil {
			t.Fatal(err)
		}
		return src
	}
	src := save(api.LogSource{Kind: "device", Name: "匿名探头", Target: h.node.ID, Selector: "log", Enabled: true, NotifyCollector: true})
	provider := logProvider(s)
	g, err := graphs.WithProviders(h.runtime(), provider)
	if err != nil {
		t.Fatal(err)
	}
	w := work.NewWorker(h.bus)
	g.Register(w)
	// Run only the graph route. An ordinary device subscription is not needed.
	prepare := func() (work.Job, work.Command) {
		job, err := h.bus.Claim(actor, rand.Text(), time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		result, err := w.Handlers[work.Route{Module: "engine", Name: "step"}](actor, job)
		if err != nil {
			t.Fatal(err)
		}
		return job, result
	}
	conditions := map[string]string{"source": src.ID + "@1", "level": "ERROR", "contains": "overheat", "seconds": "90", "limit": "3", "notify": "collector"}
	for key, bad := range map[string]string{"source": src.ID, "seconds": "86401", "limit": "101", "notify": "someone", "contains": "bearer testdata"} {
		base := conditions[key]
		conditions[key] = bad
		check, err := g.Preview(actor, api.SaveGraph{Draft: signalDraft(provider.Spec, conditions)})
		if err != nil || len(check.Issues) == 0 {
			t.Fatal(key, check, err)
		}
		conditions[key] = base
	}
	ref := publishGraph(t, g, actor, signalDraft(provider.Spec, conditions))
	run := func(ref api.GraphRef, count, state string) {
		t.Helper()
		id := signalStart(t, g, actor, ref)
		job, commit := prepare()
		if err := h.bus.Finish(actor, job, commit); err != nil {
			t.Fatal(err)
		}
		r := signalResult(t, g, actor, id)
		if r["count"] != count || r["delivery"] != state || r["matched"] != strconv.FormatBool(count != "0") {
			t.Fatal(r)
		}
	}
	var seq int64
	emit := func(level, code, message string, age time.Duration, retained bool) {
		t.Helper()
		h.advance(time.Millisecond)
		seq++
		raw, _ := json.Marshal(map[string]string{"level": level, "code": code, "message": message})
		v := h.value("log", string(raw), seq)
		v.SampledAt -= age.Milliseconds()
		v.Retained = retained
		stored, err := h.client.ReportEvent(t.Context(), v)
		if err != nil || retained != (stored.Disposition == "history") {
			t.Fatal(stored, err)
		}
	}
	emit("ERROR", "overheat", "too old", 91*time.Second, false)
	emit("INFO", "overheat", "info", 0, false)
	emit("ERROR", "overheat", "retained", 0, true)
	emit("ERROR", "other", "overheat password=do-not-match", 0, false)
	run(ref, "0", "no_match")
	emit("ERROR", "OverHeat", "password=do-not-match", 0, false)
	cursor, err := s.Open(owner, api.LogRequest{LogRef: src.LogRef, Position: "start"})
	if err != nil {
		t.Fatal(err)
	}
	page, err := s.Poll(owner, cursor)
	if err != nil || len(page.Lines) != 4 || !strings.Contains(page.Lines[3].Text, "已脱敏") || strings.Contains(fmt.Sprint(page), "do-not-match") {
		t.Fatal(page, err)
	}
	if err = s.Close(owner, cursor); err != nil {
		t.Fatal(err)
	}
	// Three different run keys and simultaneous commits observe one event.
	var group sync.WaitGroup
	ids := []api.RunRef{}
	for range 3 {
		ids = append(ids, signalStart(t, g, actor, ref))
		job, commit := prepare()
		group.Go(func() {
			if e := h.bus.Finish(actor, job, commit); e != nil {
				t.Error(e)
			}
		})
	}
	group.Wait()
	states := map[string]int{}
	for _, id := range ids {
		r := signalResult(t, g, actor, id)
		if r["count"] != "1" {
			t.Fatal(r)
		}
		states[r["delivery"]]++
	}
	if states["sent"] != 1 || states["duplicate"] != 2 {
		t.Fatal(states)
	}
	emit("ERROR", "lab", "overheat", 0, false)
	conditions["quietUntil"] = strconv.FormatInt(h.now.Add(time.Second).UnixMilli(), 10)
	muted := publishGraph(t, g, actor, signalDraft(provider.Spec, conditions))
	run(muted, "2", "muted")
	h.advance(2 * time.Second)
	run(muted, "2", "muted")
	emit("ERROR", "lab", "overheat", 0, false)
	emit("ERROR", "lab", "overheat", 0, false)
	run(muted, "3", "sent")
	run(muted, "3", "duplicate")
	emit("ERROR", "lab", "overheat", 0, false)
	conditions["notify"] = "none"
	run(publishGraph(t, g, actor, signalDraft(provider.Spec, conditions)), "3", "disabled")
	conditions["notify"] = "self"
	run(publishGraph(t, g, actor, signalDraft(provider.Spec, conditions)), "3", "sent")
	self, err := noticeService(h.runtime()).List(actor, api.NoticeQuery{NodeID: h.node.ID})
	if err != nil || len(self.Items) != 1 {
		t.Fatal(self, err)
	}
	conditions["notify"] = "collector"
	stop := func(before func()) {
		t.Helper()
		id := signalStart(t, g, actor, ref)
		job, commit := prepare()
		if commit == nil {
			t.Fatal("step must be authorized before the change")
		}
		before()
		if err := h.bus.Finish(actor, job, commit); err != nil {
			t.Fatal(err)
		}
		p, err := g.Progress(actor, id)
		if err != nil || p.Run.Status != "cancelled" {
			t.Fatal(p, err)
		}
	}
	stop(func() { src.NotifyCollector = false; src = save(src) })
	conditions["source"] = fmt.Sprintf("%s@%d", src.ID, src.Revision)
	ref = publishGraph(t, g, actor, signalDraft(provider.Spec, conditions))
	denied := signalStart(t, g, actor, ref)
	job, commit := prepare()
	if commit != nil {
		t.Fatal("collector did not opt in")
	}
	if err := h.bus.Finish(actor, job, commit); err != nil {
		t.Fatal(err)
	}
	if p, err := g.Progress(actor, denied); err != nil || p.Run.Status != "cancelled" {
		t.Fatal(p, err)
	}
	src.NotifyCollector = true
	src = save(src)
	conditions["source"] = fmt.Sprintf("%s@%d", src.ID, src.Revision)
	ref = publishGraph(t, g, actor, signalDraft(provider.Spec, conditions))
	stop(func() {
		if err := h.s.Withdraw(h.admin, withdraw(notifyGrant)); err != nil {
			t.Fatal(err)
		}
	})
	inbox, err := noticeService(h.runtime()).List(owner, api.NoticeQuery{NodeID: h.node.ID})
	if err != nil || len(inbox.Items) != 2 {
		t.Fatal(inbox, err)
	}
	t.Log("90s ERROR x3", states, "quiet replay muted, new event sent, recipient revocation blocked, notices", len(inbox.Items))
	// Even with an older match in range, exhausting the scan budget must
	// not yield a false negative or partial success.
	conditions["notify"] = "none"
	ref = publishGraph(t, g, actor, signalDraft(provider.Spec, conditions))
	for range 513 {
		emit("INFO", "lab", "ok", 0, false)
	}
	overflow := signalStart(t, g, actor, ref)
	job, commit = prepare()
	if err := h.bus.Finish(actor, job, commit); err != nil {
		t.Fatal(err)
	}
	if p, err := g.Progress(actor, overflow); err != nil || p.Run.Status != "failed" || p.Steps[1].Reason != "window_incomplete" {
		t.Fatal(p, err)
	}
}

// Use a clean instance here. The notification test intentionally leaves normal
// subscription events pending, which blocks module shutdown.
func TestGraphSignalCatalog(t *testing.T) {
	h := featureFixture(t, catalog.Bundle, nodes.Bundle, identity.Bundle, telemetry.Bundle, services.Bundle, logs.Bundle, engine.Bundle)
	_, actor, _ := h.operator(t, "author", "engine.read", "engine.create")
	s := &stream.Service{Runtime: h.runtime()}
	g, err := graphs.WithProviders(h.runtime(), logProvider(s), qualityProvider(h.runtime()))
	if err != nil {
		t.Fatal(err)
	}
	check := func(logs, quality bool) {
		t.Helper()
		current, err := g.Catalog(actor)
		if err != nil {
			t.Fatal(err)
		}
		visible := map[string]bool{}
		for _, spec := range current {
			visible[spec.Type] = true
		}
		if visible["logs.window"] != logs || visible["telemetry.quality"] != quality {
			t.Fatal(visible)
		}
	}
	check(true, true)
	h.activate(t, "telemetry", false)
	check(false, false)
	h.activate(t, "telemetry", true)
	check(true, true)
	h.activate(t, "logs", false)
	check(false, true)
}

func TestGraphPropertyQuality(t *testing.T) {
	h := sensorFixture(t, engine.Bundle)
	_, ctx, _ := h.operator(t, "analysis", "engine.read", "engine.edit", "engine.create", "engine.publish", "engine.run", "telemetry.read", "telemetry.history")
	p := qualityProvider(h.runtime())
	g, err := graphs.WithProviders(h.runtime(), p)
	if err != nil {
		t.Fatal(err)
	}
	d := signalDraft(p.Spec, map[string]string{"node": fmt.Sprintf("%s@%d", h.node.ID, h.node.Revision), "field": "temperature", "seconds": "60"})
	end := d.Nodes[2]
	d.Nodes[2] = api.GraphNode{ID: "route", Type: "engine.switch", Version: 1, Inputs: []api.GraphInput{{Name: "case", From: "check", Port: "quality"}}}
	d.Edges[1].To = "route"
	for _, label := range []string{"good", "missing", "error", "stale", "default"} {
		end.ID = "end_" + label
		d.Nodes = append(d.Nodes, end)
		d.Edges = append(d.Edges, api.GraphEdge{From: "route", To: end.ID, When: label})
	}
	ref := publishGraph(t, g, ctx, d)
	w := work.NewWorker(h.bus)
	g.Register(w)
	w.OnError = func(err error) { t.Error(err) }
	check := func(want string) {
		t.Helper()
		id := signalStart(t, g, ctx, ref)
		w.Cycle(ctx)
		progress, err := g.Progress(ctx, id)
		if err != nil || progress.Run.Status != "success" || len(progress.Steps) != len(d.Nodes) || len(progress.Attempts) != 1 {
			t.Fatal(progress, err)
		}
		var reached int
		for _, step := range progress.Steps {
			if !strings.HasPrefix(step.Node, "end_") || step.Status == "skipped" {
				continue
			}
			if step.Node != "end_"+want {
				t.Fatalf("wanted quality %s, reached %s (%s)", want, step.Node, step.Status)
			}
			reached++
			out := map[string]string{}
			for _, value := range step.Outputs {
				out[value.Name] = value.Value
			}
			if step.Status != "success" || out["quality"] != want || out["fresh"] != strconv.FormatBool(want == "good") || len(out) != 2 {
				t.Fatal(want, step)
			}
		}
		if reached != 1 {
			t.Fatal(want, progress)
		}
	}
	check("missing")
	replay := h.value("temperature", "30", 1)
	replay.Retained = true
	h.report(t, replay, "history")
	check("missing")
	h.report(t, h.value("temperature", "35", 1), "current")
	check("good")
	h.advance(time.Second)
	bad := h.value("temperature", "36", 2)
	bad.Quality = "bad"
	h.report(t, bad, "history")
	check("error")
	h.advance(time.Second)
	held := h.value("temperature", "40", 3)
	held.Retained = true
	h.report(t, held, "history")
	check("error")

	// A failed report from the previous connection may have a later
	// device timestamp than the first trusted report after reconnect.
	if err := h.client.Connect(t.Context()); err != nil {
		t.Fatal(err)
	}
	check("stale")
	resumed := h.value("temperature", "33", 1)
	resumed.SampledAt -= 1500
	h.report(t, resumed, "current")
	if v := h.field(t, "temperature"); v.Actual == nil || v.Actual.SampledAt != resumed.SampledAt || v.Actual.Stale {
		t.Fatal("current reading missing after reconnect")
	}
	check("good")
	// The same connection's newer bad sample still takes precedence,
	// even if both new samples predate the old error.
	fault := h.value("temperature", "34", 2)
	fault.SampledAt = resumed.SampledAt + 1
	fault.Quality = "bad"
	h.report(t, fault, "history")
	check("error")
	h.advance(time.Second)
	h.report(t, h.value("temperature", "25", 4), "current")
	h.advance(60*time.Second - time.Millisecond)
	check("good")
	h.advance(time.Millisecond)
	check("stale")
}

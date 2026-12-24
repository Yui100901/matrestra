package host

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func TestGraphSettingsFreezeAcrossWaitAndRecheckAtWake(t *testing.T) {
	h := newProjectLab(t, engine.Bundle)
	g := graphService(t, h.roleLab)
	g.ResolveSetting = h.service.ResolveSetting
	h.service.SettingUsers = g.SettingUsers
	project := h.workspace(t, "灯光")
	editor, _ := settingEditor(t, h, "engine.create", "engine.read", "engine.edit", "engine.publish", "engine.run", "engine.rules", "engine.invoke")
	c := api.SettingChange{SettingScope: api.SettingScope{ProjectID: project.ProjectID, Environment: project.Environment}, Name: "interval", Kind: "number", Value: "5", Change: "灯光测试周期"}
	pin := publishSetting(t, h, editor, c)
	secs := "60"
	d := graphSequence(api.GraphNode{ID: "wait", Type: "engine.wait", Version: 1, Inputs: []api.GraphInput{{Name: "seconds", Value: &secs}}})
	d.Nodes[0].Sources = []string{"MANUAL", "API"}
	d.Nodes[0].Parameters = []api.GraphPort{{Name: "period", Kind: "number", Setting: &pin.SettingRef}}
	d.Nodes[2].Outputs = []api.GraphPort{{Name: "period", Kind: "number", Required: true}}
	d.Nodes[2].Inputs = []api.GraphInput{{Name: "period", From: "entry", Port: "period"}}
	noProject := graphService(t, h.roleLab)
	if _, err := noProject.Save(editor, api.SaveGraph{Name: "没有项目提供方", Draft: d}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("no provider", err)
	}
	m, other, _ := h.operator(t, "other", "engine.create", "engine.read", "engine.run", "engine.invoke", "engine.publish")
	if _, err := g.Save(other, api.SaveGraph{Name: "越权", Draft: d}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("unreadable", err)
	}
	d.Nodes[0].Parameters[0].Kind = "text"
	if _, err := g.Save(editor, api.SaveGraph{Name: "类型不符", Draft: d}); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("mismatch", err)
	}
	d.Nodes[0].Parameters[0].Kind = "number"
	c.Base, c.Value = pin.SettingRef, "9"
	before, err := h.service.PreviewSetting(editor, c)
	if err != nil || len(before.Users) != 0 {
		t.Fatal(before, err)
	}
	saved, err := g.Save(editor, api.SaveGraph{Name: "核对权限", Draft: d})
	if err != nil {
		t.Fatal(err)
	}
	check := api.SaveGraph{ID: saved.ID, Revision: saved.Revision, Name: saved.Name, Draft: d}
	if _, err := g.Preview(other, check); !errors.Is(err, access.ErrDenied) {
		t.Fatal("preview without access", err)
	}
	preview, err := g.Preview(editor, check)
	if err != nil || preview.Plan == nil {
		t.Fatal(preview, err)
	}
	if _, err := g.Publish(other, api.PublishGraph{ID: saved.ID, Revision: saved.Revision, Digest: preview.Plan.Digest}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("publish without access", err)
	}
	ref := publishGraph(t, g, editor, d)
	if _, err := h.service.ReviewSetting(editor, api.SettingReview{Change: c, Stamp: before.Stamp, Proof: operatorProof()}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("new graph not reflected in confirmation", err)
	}
	public, err := g.Version(other, ref)
	if err != nil {
		t.Fatal(err)
	}
	port := func() api.GraphPort {
		for _, n := range public.Plan.Draft.Nodes {
			if n.ID == "entry" {
				return n.Parameters[0]
			}
		}
		t.Fatal("missing entry")
		return api.GraphPort{}
	}()
	if port.Default != nil || port.Setting == nil || *port.Setting != pin.SettingRef {
		t.Fatal("exposed value or lost pin", port)
	}
	impact, err := h.service.PreviewSetting(editor, c)
	if err != nil || len(impact.Users) != 1 || impact.Users[0].ID != ref.ID || impact.Users[0].Pinned != 1 {
		t.Fatal("missing graph", impact, err)
	}
	_, limited, _ := h.operator(t, "limited", "projects.read", "projects.settings")
	history, err := h.service.SettingHistory(limited, pin.SettingRef)
	if err != nil || len(history.Users) != 0 {
		t.Fatal("hidden graph", history, err)
	}
	in := api.StartGraph{GraphRef: ref, Entry: "entry", Key: "frozen"}
	if _, err := g.Start(other, in); !errors.Is(err, access.ErrDenied) {
		t.Fatal("unauthorized run", err)
	}
	in.Inputs = []api.GraphValue{{Name: "period", Value: "5"}}
	if _, err := g.Start(editor, in); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("overrode pin", err)
	}
	in.Inputs = nil
	first, err := g.Start(editor, in)
	if err != nil || first.Status != "running" {
		t.Fatal(first, err)
	}
	v2 := publishSetting(t, h, editor, c)
	if v2.Version != 2 {
		t.Fatal(v2)
	}
	if _, err := g.Progress(other, api.RunRef{ID: first.ID}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("disclosed output", err)
	}
	w := work.NewWorker(h.bus)
	g.Register(w)
	w.OnError = func(err error) { t.Fatal(err) }
	h.now = h.now.Add(time.Minute)
	w.Cycle(editor)
	result, err := g.Progress(editor, api.RunRef{ID: first.ID})
	if err != nil || result.Run.Status != "success" || !slices.Equal(result.Steps[2].Outputs, []api.GraphValue{{Name: "period", Value: "5"}}) {
		t.Fatal("drift", result, err)
	}
	in.Key = "another"
	accessGrant := h.bind(t, m, h.create(t, "read-settings", "projects.read", "projects.settings"), domain.Whole)
	later, err := g.Start(other, in)
	if err != nil || later.InputDigest != first.InputDigest {
		t.Fatal("republishing settings changed graph", later, err)
	}
	if err := h.s.Withdraw(h.admin, withdraw(accessGrant)); err != nil {
		t.Fatal(err)
	}
	h.now = h.now.Add(time.Minute)
	w.Cycle(editor)
	cancelled, err := g.Progress(editor, api.RunRef{ID: later.ID})
	if err != nil || cancelled.Run.Status != "cancelled" || cancelled.Steps[2].Iteration != 0 {
		t.Fatal("continued without grant", cancelled, err)
	}
	lab := ruleLab{roleLab: h.roleLab, operatorCtx: editor, svc: g}
	rule := lab.enable(t, api.RuleSpec{GraphID: ref.ID, Version: ref.Version, Entry: "entry", Source: "API"})
	invoke := api.RuleInvoke{RuleRef: rule.RuleRef, Key: "unique"}
	if out, err := g.Invoke(other, invoke); err != nil || out.Reason != "denied" {
		t.Fatal("API caller must also read", out, err)
	}
	original, err := g.Invoke(editor, invoke)
	if err != nil || original.Reason != "started" {
		t.Fatal(original, err)
	}
	if out, err := g.Invoke(editor, invoke); err != nil || out.Reason != "duplicate" || out.RunID != original.RunID {
		t.Fatal("dedup mismatch", out, err)
	}
	invoke.Key = "spoof"
	invoke.Inputs = []api.GraphValue{{Name: "period", Value: "9"}}
	if out, err := g.Invoke(editor, invoke); err != nil || out.Reason != "input" {
		t.Fatal("API override", out, err)
	}
}

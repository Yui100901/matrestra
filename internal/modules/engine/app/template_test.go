package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/modules/engine/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type templateFixture struct{ denied bool }

func (r *templateFixture) TemplateResource(_ context.Context, _ *sql.Tx, _ access.Subject, q contract.TemplateRequest) (contract.TemplateResource, error) {
	if r.denied || q.Source && q.Project != "a" || !q.Source && (q.Project != "b" || strings.Contains(q.Ref, "old")) {
		return contract.TemplateResource{}, access.ErrDenied
	}
	p := contract.TemplateResource{Machine: q.Ref, Description: "new"}
	name := "newbin"
	if q.Source {
		name = "oldbin"
		p.Description = "source-binding"
	}
	product := contract.TemplateProduct{Name: name, Kind: "file"}
	p.Products = map[string]contract.TemplateProduct{"artifact": product, api.ProductPort(name): product}
	return p, nil
}

func portableFixture(t *testing.T) (*templateSession, *templateFixture) {
	t.Helper()
	reg, err := domain.NewRegistry(
		api.StepSpec{Provider: "delivery", Type: "delivery.shell", Title: "build", Version: 1, Timeout: 60, Recovery: "query",
			Inputs:  []api.GraphPort{{Name: "profile", Kind: "text", Required: true}, {Name: "repository", Kind: "repository"}, {Name: "credential", Kind: "credential"}},
			Outputs: []api.GraphPort{{Name: "artifact", Kind: "artifact"}}},
		api.StepSpec{Provider: "delivery", Type: "delivery.deploy", Title: "deploy", Version: 1, Timeout: 60, Recovery: "query",
			Inputs: []api.GraphPort{{Name: "target", Kind: "text", Required: true}, {Name: "artifact", Kind: "artifact", Required: true}}},
	)
	if err != nil {
		t.Fatal(err)
	}
	repo, profile, target1, target2 := strings.Repeat("A", 26), "oldprofile@6", "oldserver1@3", "oldserver2@7"
	graph := api.GraphDraft{
		Nodes: []api.GraphNode{
			{ID: "oldentry", Type: "engine.start", Version: 1, Label: "private note", Sources: []string{"MANUAL", "WEBHOOK", "CRON"}, Parameters: []api.GraphPort{{Name: "oldrepo", Kind: "repository", Required: true, Default: &repo}}},
			{ID: "oldbuild", Type: "delivery.shell", Version: 1, Inputs: []api.GraphInput{{Name: "profile", Value: &profile}, {Name: "repository", From: "oldentry", Port: "oldrepo"}}},
			{ID: "fanout", Type: "engine.parallel", Version: 1},
			{ID: "oldA", Type: "delivery.deploy", Version: 1, Inputs: []api.GraphInput{{Name: "target", Value: &target1}, {Name: "artifact", From: "oldbuild", Port: "artifact"}}},
			{ID: "oldB", Type: "delivery.deploy", Version: 1, Inputs: []api.GraphInput{{Name: "target", Value: &target2}, {Name: "artifact", From: "oldbuild", Port: api.ProductPort("oldbin")}}},
			{ID: "oldjoin", Type: "engine.join", Version: 1},
			{ID: "oldend", Type: "engine.end", Version: 1},
			{ID: "unsafe", Type: "engine.start", Version: 1, Sources: []string{}},
			{ID: "call", Type: "engine.call", Version: 1},
		},
		Edges: []api.GraphEdge{{From: "oldentry", To: "oldbuild"}, {From: "oldbuild", To: "fanout"}, {From: "fanout", To: "oldA"}, {From: "fanout", To: "oldB"},
			{From: "oldA", To: "oldjoin"}, {From: "oldB", To: "oldjoin"}, {From: "oldjoin", To: "oldend"}, {From: "unsafe", To: "call"}},
	}
	resolver := &templateFixture{}
	return &templateSession{service: &Service{}, ctx: t.Context(), provider: resolver, registry: reg, entries: []string{"oldentry", "unsafe"},
		source: api.GraphRecord{GraphSummary: api.GraphSummary{ProjectID: "a"}, Draft: graph},
		target: api.GraphRecord{GraphSummary: api.GraphSummary{ProjectID: "b", Revision: 3}, Draft: api.GraphDraft{
			Nodes: []api.GraphNode{{ID: "copy_3_1", Type: "engine.start", Version: 1, Sources: []string{}}},
			Edges: []api.GraphEdge{{From: "copy_3_1", To: "copy_3_2"}},
		}},
	}, resolver
}

func templateChoices(t *testing.T, x *templateSession) api.GraphTemplatePlan {
	t.Helper()
	s := x.sketch(1, x.entries[0])
	if len(s.info.Issues) != 0 || len(s.info.Fields) != 5 {
		t.Fatal(s.info)
	}
	b := api.GraphTemplatePlan{Entry: 1}
	for _, f := range s.info.Fields {
		value := "new" + f.Key + "@1"
		switch f.Kind {
		case "repository":
			value = strings.Repeat("B", 26)
		case "product":
			if f.ProductKind != "file" || f.Parent == "" {
				t.Fatal("lost product type")
			}
			value = api.ProductPort("newbin")
		}
		b.Bindings = append(b.Bindings, api.GraphTemplateBinding{Key: f.Key, Value: value})
	}
	return b
}

func TestTemplateWaitNeedsFreshValue(t *testing.T) {
	x, _ := portableFixture(t)
	seconds := "579"
	x.source.Draft = api.GraphDraft{
		Nodes: []api.GraphNode{
			{ID: "oldentry", Type: "engine.start", Version: 1, Sources: []string{"CRON"}},
			{ID: "pause", Type: "engine.wait", Version: 1, Inputs: []api.GraphInput{{Name: "seconds", Value: &seconds}}},
			{ID: "done", Type: "engine.end", Version: 1},
		},
		Edges: []api.GraphEdge{{From: "oldentry", To: "pause"}, {From: "pause", To: "done"}},
	}
	info := x.sketch(1, "oldentry").info
	if len(info.Fields) != 1 || info.Fields[0].Kind != "seconds" {
		t.Fatal(info)
	}
	b := api.GraphTemplatePlan{Entry: 1}
	if _, err := x.preview(b); err == nil {
		t.Fatal("accepted missing replacement")
	}
	for _, value := range []string{"0", "1.2", "86401", "007", "30"} {
		b.Bindings = []api.GraphTemplateBinding{{Key: info.Fields[0].Key, Value: value}}
		p, err := x.preview(b)
		if err != nil {
			t.Fatal(err)
		}
		if value != "30" {
			if p.Fragment != nil || len(p.Issues) == 0 {
				t.Fatal("accepted invalid delay")
			}
			continue
		}
		if p.Fragment == nil || *p.Fragment.Nodes[1].Inputs[0].Value != value {
			t.Fatal("replacement not applied")
		}
		raw, _ := json.Marshal([]any{info, p.Fragment, p.Changes})
		if strings.Contains(string(raw), seconds) || strings.Contains(string(raw), "CRON") {
			t.Fatal("source delay or trigger exposed")
		}
	}
}

func TestTemplateRestrictedRuntimeInput(t *testing.T) {
	x, _ := portableFixture(t)
	x.source.Draft.Nodes[0].Parameters[0].Overrides = []string{"WEBHOOK"}
	p, err := x.preview(templateChoices(t, x))
	if err != nil || p.Fragment == nil || len(p.Fragment.Nodes[0].Parameters) != 0 {
		t.Fatal("restricted source became manually overridable", err)
	}
	v := p.Fragment.Nodes[1].Inputs[1]
	if v.From != "" || v.Value == nil || *v.Value != strings.Repeat("B", 26) {
		t.Fatal("lost target binding")
	}
}

func TestTemplateProjection(t *testing.T) {
	x, _ := portableFixture(t)
	before, _ := json.Marshal(x.source)
	b := templateChoices(t, x)
	p, err := x.preview(b)
	if err != nil || p.Fragment == nil || len(p.Fragment.Nodes) != 7 || len(p.Digest) != 64 {
		t.Fatal(err, p)
	}
	next, err := x.preview(b)
	if err != nil || !reflect.DeepEqual(p, next) {
		t.Fatal("non-deterministic preview", err)
	}
	after, _ := json.Marshal(x.source)
	if string(before) != string(after) {
		t.Fatal("mutated source")
	}
	raw, _ := json.Marshal([]any{x.sketch(1, "oldentry").info, p})
	for _, marker := range []string{"old", "private note", "source-binding", strings.Repeat("A", 26), "WEBHOOK", "CRON", "copy_3_1", "copy_3_2"} {
		if strings.Contains(string(raw), marker) {
			t.Fatal("leaked source field", marker)
		}
	}
	if strings.Count(string(raw), api.ProductPort("newbin")) != 2 || len(p.Fragment.Nodes[0].Sources) > 0 || !strings.Contains(string(raw), strings.Repeat("B", 26)) {
		t.Fatal("lost mapping")
	}
	if _, issues := x.registry.Compile(*p.Fragment); len(issues) > 0 {
		t.Fatal(issues)
	}
}

func TestTemplateRejectsUnsafeProjection(t *testing.T) {
	for _, kind := range []string{"credential", "inline credential", "git environment", "unmapped parameter", "unknown field", "cross-entry edge", "subflow", "stale permission", "unknown key", "wrong product", "same physical target", "duplicate binding"} {
		t.Run(kind, func(t *testing.T) {
			x, resolver := portableFixture(t)
			b := templateChoices(t, x)
			src := &x.source.Draft
			switch kind {
			case "credential":
				src.Nodes[0].Parameters = append(src.Nodes[0].Parameters, api.GraphPort{Name: "credential", Kind: "credential"})
			case "inline credential":
				id := "opaque@2"
				src.Nodes[1].Inputs = append(src.Nodes[1].Inputs, api.GraphInput{Name: "credential", Value: &id})
			case "git environment":
				src.Nodes[0].Environment = []api.GraphEnvironmentSource{{Kind: "file", LockID: "old-lock", Alias: "app", Path: ".env"}}
			case "unmapped parameter":
				src.Nodes[0].Parameters = append(src.Nodes[0].Parameters, api.GraphPort{Name: "unused", Kind: "text"})
			case "unknown field":
				src.Nodes[1].Inputs = append(src.Nodes[1].Inputs, api.GraphInput{Name: "script"})
			case "cross-entry edge":
				src.Edges = append(src.Edges, api.GraphEdge{From: "unsafe", To: "oldjoin"})
			case "subflow":
				b.Entry = 2
			case "stale permission":
				resolver.denied = true
			case "unknown key":
				b.Bindings[0].Key = "untrusted"
			case "wrong product":
				i := slices.IndexFunc(b.Bindings, func(v api.GraphTemplateBinding) bool { return v.Value == api.ProductPort("newbin") })
				b.Bindings[i].Value = api.ProductPort("other")
			case "same physical target":
				for i, f := range x.sketch(1, "oldentry").info.Fields {
					if f.Kind == "target" {
						b.Bindings[i].Value = "same@3"
					}
				}
			case "duplicate binding":
				b.Bindings[1] = b.Bindings[0]
			}
			p, err := x.preview(b)
			if p.Fragment != nil || p.Digest != "" || err == nil && len(p.Issues) == 0 {
				t.Fatal("accepted", p)
			}
			if err != nil && !errors.Is(err, access.ErrInvalid) {
				t.Fatal(err)
			}
		})
	}
}

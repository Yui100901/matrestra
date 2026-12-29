package host

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine"
	graphs "github.com/Yui100901/matrestra/internal/modules/engine/app"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/modules/notes"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func graphService(t *testing.T, h *roleLab, specs ...api.StepSpec) *graphs.Service {
	t.Helper()
	s, err := graphs.New(h.runtime(), specs...)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func graphExample() api.GraphDraft {
	zero := "0"
	return api.GraphDraft{
		Nodes: []api.GraphNode{
			{ID: "start", Type: "engine.start", Version: 1, Sources: []string{"MANUAL"}, Parameters: []api.GraphPort{{Name: "n", Kind: "number", Required: true}}},
			{ID: "test", Type: "engine.greater", Version: 1, Inputs: []api.GraphInput{{Name: "left", From: "start", Port: "n"}, {Name: "right", Value: &zero}}},
			{ID: "choice", Type: "engine.branch", Version: 1, Inputs: []api.GraphInput{{Name: "condition", From: "test", Port: "value"}}},
			{ID: "yes", Type: "engine.add", Version: 1, Inputs: []api.GraphInput{{Name: "left", From: "start", Port: "n"}, {Name: "right", Value: &zero}}},
			{ID: "no", Type: "engine.add", Version: 1, Inputs: []api.GraphInput{{Name: "left", From: "start", Port: "n"}, {Name: "right", Value: &zero}}},
			{ID: "join", Type: "engine.join", Version: 1},
			{ID: "end", Type: "engine.end", Version: 1, Outputs: []api.GraphPort{{Name: "positive", Kind: "boolean", Required: true}}, Inputs: []api.GraphInput{{Name: "positive", From: "test", Port: "value"}}},
		},
		Edges: []api.GraphEdge{{From: "start", To: "test"}, {From: "test", To: "choice"}, {From: "choice", To: "yes", When: "true"}, {From: "choice", To: "no", When: "false"}, {From: "yes", To: "join"}, {From: "no", To: "join"}, {From: "join", To: "end"}},
	}
}

func publishGraph(t *testing.T, s *graphs.Service, ctx context.Context, d api.GraphDraft) api.GraphRef {
	t.Helper()
	in := api.SaveGraph{Name: "计算", Draft: d}
	saved, err := s.Save(ctx, in)
	if err != nil {
		t.Fatal("save", err)
	}
	in.ID, in.Revision = saved.ID, saved.Revision
	preview, err := s.Preview(ctx, in)
	if err != nil || preview.Plan == nil {
		t.Fatal(err, preview.Issues)
	}
	publish := api.PublishGraph{ID: saved.ID, Revision: saved.Revision, Digest: preview.Plan.Digest}
	v, err := s.Publish(ctx, publish)
	if err != nil || v.Version != 1 {
		t.Fatal("publish", err, v)
	}
	if _, err := s.Publish(ctx, publish); !errors.Is(err, access.ErrConflict) {
		t.Fatal("duplicate", err)
	}
	return api.GraphRef{ID: saved.ID, Version: v.Version}
}

func TestGraphPublication(t *testing.T) {
	h := featureFixture(t, engine.Bundle)
	_, ctx, _ := h.operator(t, "editor", "engine.create", "engine.read", "engine.edit", "engine.publish")
	s := graphService(t, h)
	if _, err := s.Catalog(h.admin); !errors.Is(err, access.ErrDenied) {
		t.Fatal("admin", err)
	}
	ref := publishGraph(t, s, ctx, graphExample())
	other := publishGraph(t, s, ctx, graphExample())
	d, err := s.Detail(ctx, ref)
	if err != nil || d.Latest != 1 || len(d.Versions) != 1 || len(d.Draft.Nodes) != 7 {
		t.Fatal("detail", err, d)
	}
	reader, read := h.account(t, "reader")
	h.bind(t, reader, h.create(t, "read-one", "engine.read"), contract.Scope(ref.ID))
	if list, err := s.List(read); err != nil || len(list) != 1 || list[0].ID != ref.ID {
		t.Fatal("filtered", list, err)
	}
	if _, err := s.Version(read, other); !errors.Is(err, access.ErrDenied) {
		t.Fatal("other", err)
	}
	in := api.SaveGraph{Name: "修改", ID: d.ID, Revision: d.Revision, Draft: graphExample()}
	in.Draft.Nodes[0].Label = "已编辑"
	if _, err := s.Save(read, in); !errors.Is(err, access.ErrDenied) {
		t.Fatal("read only", err)
	}
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for range 2 {
		wg.Go(func() { _, err := s.Save(ctx, in); results <- err })
	}
	wg.Wait()
	a, b := <-results, <-results
	if a != nil && b != nil || a == nil && b == nil || !errors.Is(errors.Join(a, b), access.ErrConflict) {
		t.Fatal(a, b)
	}
	if _, err := s.Preview(ctx, in); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale preview", err)
	}
	if _, err := s.Publish(ctx, api.PublishGraph{ID: d.ID, Revision: 2, Digest: d.Versions[0].Digest}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale digest", err)
	}
	v, err := s.Version(read, ref)
	if err != nil || !v.Available || v.Plan.Digest != d.Versions[0].Digest {
		t.Fatal("immutable", err)
	}
	for _, n := range v.Plan.Draft.Nodes {
		if n.Label != "" {
			t.Fatal("drift")
		}
	}
	in.Revision = 2
	in.Draft.Nodes[0].Sources = nil
	saved, err := s.Save(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	in.Revision = saved.Revision
	preview, err := s.Preview(ctx, in)
	if err != nil || preview.Plan != nil || len(preview.Issues) == 0 || preview.Issues[0].Field != "sources" {
		t.Fatal("diagnostic", preview, err)
	}
	if _, err := s.Publish(ctx, api.PublishGraph{ID: d.ID, Revision: in.Revision}); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("invalid published", err)
	}
	h.activate(t, "engine", false)
	if _, err := s.Detail(ctx, ref); !errors.Is(err, access.ErrDenied) {
		t.Fatal("disabled", err)
	}
}

func TestGraphDraftConnectionConditions(t *testing.T) {
	h := featureFixture(t, engine.Bundle)
	_, ctx, _ := h.operator(t, "editor", "engine.create", "engine.read", "engine.edit")
	s := graphService(t, h)
	in := api.SaveGraph{Name: "多路选择", Draft: graphExample()}
	// Incomplete wiring is allowed. Unsafe text must not enter draft history
	// while the user is still connecting the other branches.
	in.Draft.Nodes[2].Type = "engine.switch"
	in.Draft.Edges = in.Draft.Edges[:3]
	in.Draft.Edges[2].When = strings.Repeat("甲", 80)
	saved, err := s.Save(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	in.ID, in.Revision = saved.ID, saved.Revision
	for _, value := range []string{strings.Repeat("甲", 81), "unwanted\nline", "token=example"} {
		in.Draft.Edges[2].When = value
		if _, err := s.Save(ctx, in); !errors.Is(err, access.ErrInvalid) {
			t.Fatal("invalid condition accepted", err)
		}
	}
	got, err := s.Detail(ctx, api.GraphRef{ID: saved.ID})
	if err != nil || got.Revision != saved.Revision || len(got.Draft.Edges) != 3 || got.Draft.Edges[2].When != strings.Repeat("甲", 80) {
		t.Fatal("unexpected draft revision or condition", err)
	}
}

func TestGraphProviderAvailability(t *testing.T) {
	h := featureFixture(t, engine.Bundle, notes.Bundle)
	_, ctx, _ := h.operator(t, "editor", "engine.create", "engine.read", "engine.edit", "engine.publish")
	spec := api.StepSpec{Provider: "notes", Type: "notes.echo", Title: "示例", Version: 1, Timeout: 3, Recovery: "manual"}
	s := graphService(t, h, spec)
	d := graphExample()
	d.Nodes[3] = api.GraphNode{ID: "yes", Type: "notes.echo", Version: 1}
	ref := publishGraph(t, s, ctx, d)
	h.activate(t, "notes", false)
	catalog, err := s.Catalog(ctx)
	if err != nil || slices.ContainsFunc(catalog, func(v api.StepSpec) bool { return v.Provider == "notes" }) {
		t.Fatal(err, catalog)
	}
	v, err := s.Version(ctx, ref)
	if err != nil || v.Available {
		t.Fatal("provider disabled", err)
	}
	current, err := s.Detail(ctx, ref)
	if err != nil || current.Draft.Nodes[3].Type != "notes.echo" {
		t.Fatal("draft lost", err)
	}
	in := api.SaveGraph{ID: ref.ID, Revision: 1, Name: "示例", Draft: d}
	rev, err := s.Save(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Publish(ctx, api.PublishGraph{ID: ref.ID, Revision: rev.Revision, Digest: v.Release.Digest}); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("disabled publish", err)
	}
	publishGraph(t, s, ctx, graphExample())
	h.activate(t, "notes", true)
	if v, err := s.Version(ctx, ref); err != nil || !v.Available {
		t.Fatal("restore", err)
	}
}

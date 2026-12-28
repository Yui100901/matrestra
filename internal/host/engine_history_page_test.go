package host

import (
	"errors"
	"strconv"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestGraphHistoryPageStableCursor(t *testing.T) {
	h := featureFixture(t, engine.Bundle)
	ctx, _ := runner(t, h)
	s := graphService(t, h)
	ref := publishGraph(t, s, ctx, graphExample())
	ids := []string{}
	start := func() {
		in := api.StartGraph{GraphRef: ref, Entry: "start", Key: "run" + strconv.Itoa(len(ids)), Inputs: []api.GraphValue{{Name: "n", Value: "0"}}}
		v, err := s.Start(ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, v.ID)
	}
	for range 27 {
		start()
	}
	filter := api.GraphHistoryFilter{ID: ref.ID, Status: "success", Version: ref.Version, Search: "sTart"}
	page, err := s.HistoryPage(ctx, filter)
	if err != nil || len(page.Items) != 25 || !page.More || page.Items[0].ID != ids[26] || page.Items[24].ID != ids[2] {
		t.Fatal("first page", len(page.Items), err)
	}
	start()
	filter.Before = page.Items[24].ID
	older, err := s.HistoryPage(ctx, filter)
	if err != nil || len(older.Items) != 2 || older.More || older.Items[0].ID != ids[1] || older.Items[1].ID != ids[0] {
		t.Fatal("older page", older, err)
	}
	filter.Search = "%"
	if page, err = s.HistoryPage(ctx, filter); err != nil || len(page.Items) != 0 {
		t.Fatal("wildcards", err)
	}
	filter.Search = ""
	filter.Parent = "unrelated"
	if page, err = s.HistoryPage(ctx, filter); err != nil || len(page.Items) != 0 {
		t.Fatal("parent scope", err)
	}
	filter.Parent = ""
	filter.Entry = "star"
	if page, err = s.HistoryPage(ctx, filter); err != nil || len(page.Items) != 0 {
		t.Fatal("entry must be exact", err)
	}
	filter.Entry = "start"
	if page, err = s.HistoryPage(ctx, filter); err != nil || len(page.Items) != 2 {
		t.Fatal("entry pagination", page, err)
	}
	filter.ID = publishGraph(t, s, ctx, graphExample()).ID
	if _, err = s.HistoryPage(ctx, filter); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("cross graph cursor", err)
	}
	if _, err = s.HistoryPage(h.admin, filter); !errors.Is(err, access.ErrDenied) {
		t.Fatal("read permission", err)
	}
}

func TestGraphServiceLinks(t *testing.T) {
	h := newProjectLab(t, engine.Bundle)
	project := h.workspace(t, "service")
	_, editor, _ := h.operator(t, "editor", "engine.create", "engine.edit", "engine.read", "projects.read", "projects.manage")
	_, viewer, _ := h.operator(t, "viewer", "engine.read", "projects.read")
	_, hidden, _ := h.operator(t, "hidden", "engine.read")
	s := graphService(t, h.roleLab)
	s.CheckProject = h.service.CheckGraphProject
	pin := "target@7"
	d := graphSequence(api.GraphNode{ID: "deploy", Type: "delivery.deploy", Version: 1, Inputs: []api.GraphInput{{Name: "target", Value: &pin}}})
	save := api.SaveGraph{ProjectID: project.ProjectID, Draft: d, Name: "deployment"}
	v, err := s.Save(editor, save)
	if err != nil {
		t.Fatal(err)
	}
	q := api.GraphServiceQuery{ProjectID: project.ProjectID, TargetID: "target"}
	if _, err = s.ServiceLinks(hidden, q); !errors.Is(err, access.ErrDenied) {
		t.Fatal("project read", err)
	}
	links, err := s.ServiceLinks(viewer, q)
	if err != nil || len(links) != 1 || links[0].GraphID != v.ID || !links[0].Draft || links[0].Published {
		t.Fatal("constant target", links, err)
	}
	batch := api.GraphServiceQuery{ProjectID: project.ProjectID, TargetIDs: []string{"other", "target"}}
	if links, err := s.ServiceLinks(editor, batch); err != nil || len(links) != 1 || links[0].TargetID != "target" || links[0].Name != save.Name || links[0].Version != 0 || !links[0].Draft {
		t.Fatal("editor suggestion", links, err)
	}
	if links, err := s.ServiceLinks(viewer, batch); err != nil || len(links) != 0 {
		t.Fatal("draft suggestion for reader", links, err)
	}
	if links, err := s.ServiceLinks(hidden, batch); !errors.Is(err, access.ErrDenied) || len(links) != 0 {
		t.Fatal("hidden project", links, err)
	}
	for _, bad := range []api.GraphServiceQuery{{ProjectID: project.ProjectID}, {ProjectID: project.ProjectID, TargetID: "target", TargetIDs: batch.TargetIDs}, {ProjectID: project.ProjectID, TargetIDs: []string{"target", "target"}}, {ProjectID: project.ProjectID, TargetIDs: []string{"target@7"}}} {
		if _, err := s.ServiceLinks(viewer, bad); !errors.Is(err, access.ErrInvalid) {
			t.Fatal("invalid graph query", err)
		}
	}
	d.Nodes[0].Parameters = []api.GraphPort{{Name: "choice", Kind: "text", Default: &pin}}
	d.Nodes[1].Inputs = []api.GraphInput{{Name: "target", From: "entry", Port: "choice"}}
	if _, err = s.Save(editor, api.SaveGraph{ID: v.ID, Revision: v.Revision, Name: "optional", Draft: d}); err != nil {
		t.Fatal(err)
	}
	if links, err = s.ServiceLinks(viewer, q); err != nil || len(links) != 1 {
		t.Fatal("entry default", err)
	}
	q.TargetID = "targe"
	if links, err = s.ServiceLinks(viewer, q); err != nil || len(links) != 0 {
		t.Fatal("partial match", err)
	}
}

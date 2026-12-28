package host

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
)

func TestGraphImageBuildArguments(t *testing.T) {
	h := newContainerLab(t, "test")
	h.directoryArtifact(t, "FROM scratch\nCOPY data /data\n")
	grant := h.bind(t, h.user, h.create(t, "build-settings", "projects.read", "projects.settings", "projects.settings_edit", "projects.manage"), domain.Whole)
	p := h.projectLab.service
	h.graphs.CheckProject = p.CheckGraphProject
	h.graphs.ResolveSetting = p.ResolveSetting
	project := h.source.ProjectID
	set, err := p.ChangeVariableSet(h.actor, api.VariableSetChange{Action: "create", Name: "Image build", ProjectID: project})
	if err != nil {
		t.Fatal(err)
	}
	change := api.SettingChange{SettingScope: api.SettingScope{ProjectID: project, SetID: set.ID}, Name: "CHANNEL", Kind: "text", Value: "canary-release", Change: "image"}
	setting := publishSetting(t, h.projectLab, h.actor, change)
	node := dockerfileNode(h, "Custom")
	draft := api.GraphDraft{Nodes: []api.GraphNode{{ID: "start", Type: "engine.start", Version: 1, Sources: []string{"MANUAL"}}, node, {ID: "end", Type: "engine.end", Version: 1}},
		Edges: []api.GraphEdge{{From: "start", To: node.ID}, {From: node.ID, To: "end"}}}
	arg := api.BuildArgument{Name: "APP_CHANNEL", SetID: set.ID, Setting: setting.SettingRef}
	save := func(args ...api.BuildArgument) (api.GraphSummary, error) {
		draft.Nodes[1].BuildArgs = args
		return h.graphs.Save(h.actor, api.SaveGraph{Name: "Image", ProjectID: project, Draft: draft})
	}
	for _, name := range []string{"BAD NAME", "HTTP_PROXY", "TOKEN", "MATRESTRA_KEY", "BUILDKIT_PROGRESS"} {
		bad := arg
		bad.Name = name
		if _, err = save(bad); err == nil {
			t.Fatalf("accepted %q", name)
		}
	}
	if _, err = save(arg, arg); err == nil {
		t.Fatal("accepted duplicate ARG")
	}
	bad := arg
	bad.SetID = "wrong"
	if _, err = save(bad); err == nil {
		t.Fatal("set mismatch")
	}
	saved, err := save(arg)
	if err != nil {
		t.Fatal("save", err)
	}
	preview, err := h.graphs.Preview(h.actor, api.SaveGraph{Name: saved.Name, ID: saved.ID, Revision: saved.Revision, Draft: draft})
	if err != nil || preview.Plan == nil {
		t.Fatal("preview", err, preview.Issues)
	}
	pub, err := h.graphs.Publish(h.actor, api.PublishGraph{ID: saved.ID, Revision: saved.Revision, Digest: preview.Plan.Digest})
	if err != nil {
		t.Fatal("publish", err)
	}
	change.Base = setting.SettingRef
	change.Value = "latest-release"
	publishSetting(t, h.projectLab, h.actor, change)
	input := api.StartGraph{GraphRef: api.GraphRef{ID: saved.ID, Version: pub.Version}, Entry: "start", Key: "image-args"}
	run, err := h.graphs.Start(h.actor, input)
	if err != nil {
		t.Fatal("launch", err)
	}
	for range 6 {
		h.worker.Cycle(t.Context())
	}
	detail, err := h.graphs.Progress(h.actor, api.RunRef{ID: run.ID})
	if err != nil || detail.Run.Status != "success" || len(h.runtime.args) != 1 || h.runtime.args["APP_CHANNEL"] != "canary-release" {
		t.Fatal("lost pinned arguments", err, detail.Run.Status)
	}
	entries, err := h.service.List(h.actor, api.ContainerQuery{ProjectID: project})
	if err != nil || len(entries.Items) != 1 || entries.Items[0].Dockerfile == nil || len(entries.Items[0].Dockerfile.Arguments) != 1 || entries.Items[0].Dockerfile.Arguments[0] != "APP_CHANNEL" {
		t.Fatal("missing build argument names", err)
	}
	item := entries.Items[0]
	lookup, err := h.service.List(h.actor, api.ContainerQuery{ProjectID: project, ID: item.ID})
	if err != nil || !lookup.CanImage || len(lookup.Items) != 1 || lookup.Items[0].Dockerfile == nil ||
		lookup.Items[0].RunID != run.ID || lookup.Items[0].ArtifactID == "" {
		t.Fatal("could not retrieve exact Dockerfile rebuild receipt", err)
	}
	matched := false
	for _, attempt := range detail.Attempts {
		if attempt.Operation == item.ID && attempt.Node == node.ID {
			matched = true
		}
	}
	if !matched {
		t.Fatal("could not identify original immutable graph step from the operation")
	}
	data, err := json.Marshal([]any{entries, detail, preview})
	if err != nil || bytes.Contains(data, []byte("canary-release")) || bytes.Contains(data, []byte("latest-release")) {
		t.Fatal("leaked build argument")
	}
	// A restore must retain the same immutable setting reference even though
	// the selected project variable has advanced since publication.
	draft.Nodes[1].BuildArgs = nil
	if _, err = h.graphs.Save(h.actor, api.SaveGraph{ID: saved.ID, Name: saved.Name, Revision: saved.Revision, Draft: draft}); err != nil {
		t.Fatal("edit arguments", err)
	}
	restore := api.RestoreGraph{GraphRef: input.GraphRef, Latest: pub.Version, Revision: saved.Revision + 1, ProjectID: project, Digest: preview.Plan.Digest}
	restored, err := h.graphs.Restore(h.actor, restore)
	if err != nil || restored.Latest != pub.Version || restored.Revision != restore.Revision+1 {
		t.Fatal("restore historical ARG bindings", err)
	}
	current, err := h.graphs.Detail(h.actor, api.GraphRef{ID: saved.ID})
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, n := range current.Draft.Nodes {
		if n.ID == node.ID {
			found = len(n.BuildArgs) == 1 && n.BuildArgs[0] == arg
		}
	}
	if !found {
		t.Fatal("historical argument was lost or replaced with the new setting version")
	}
	if err = h.s.Withdraw(h.admin, withdraw(grant)); err != nil {
		t.Fatal(err)
	}
	input.Key = "revoked"
	if _, err = h.graphs.Start(h.actor, input); err == nil {
		t.Fatal("started with revoked settings access")
	}
}

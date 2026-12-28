package host

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	ship "github.com/Yui100901/matrestra/internal/modules/delivery/app"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func environmentFixture(t *testing.T) (*deliveryLab, api.GraphEnvironmentSource) {
	t.Helper()
	h := newDelivery(t, "projects.manage", "projects.settings", "projects.settings_edit", "engine.create", "engine.edit", "engine.read", "engine.publish", "engine.run")
	h.svc.Variables = h.service.DeliveryVariables
	h.svc.ResolveSet = h.service.DeliverySet
	h.svc.ResolveSetting = h.service.ResolveSetting
	if err := h.svc.EnableEnvironmentFiles(h.keyFor(t, ship.EnvironmentKeyPurpose)); err != nil {
		t.Fatal(err)
	}
	for file, text := range map[string]string{
		".env":       "CHANNEL=immutable-choice\nGITMODE=locked\n",
		"other.env":  "CHANNEL=alternate\n",
		"unsafe.env": "DB_PASSWORD=passphrase\n",
	} {
		if err := os.WriteFile(filepath.Join(h.dir, file), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		fixtureGit(t, h.dir, "add", "-f", file)
	}
	// Cross a storage chunk before the selected member.
	if err := os.WriteFile(filepath.Join(h.dir, "-payload"), make([]byte, 280000), 0600); err != nil {
		t.Fatal(err)
	}
	fixtureGit(t, h.dir, "add", "--", "-payload")
	fixtureGit(t, h.dir, "commit", "-qm", "env")
	lock, err := h.svc.Lock(h.actor, api.RepoRef{ProjectID: h.set.ProjectID, Revision: h.set.Revision})
	if err != nil {
		t.Fatal(err)
	}
	return h, api.GraphEnvironmentSource{Kind: "file", LockID: lock.ID, Alias: "app", Commit: lock.Pins[0].Commit, Path: ".env"}
}

func TestDeliveryEnvironmentLockedSource(t *testing.T) {
	h, file := environmentFixture(t)
	id := h.set.ProjectID
	h.changeProject(t, api.ProjectChange{Action: "environment", Name: "Lab", ProjectID: id, Revision: 1})
	details, err := h.service.Detail(h.ctx, api.ProjectRef{ID: id})
	if err != nil || len(details.Environments) != 1 {
		t.Fatal(err)
	}
	target := details.Environments[0].ID
	publishSetting(t, h.projectLab, h.actor, api.SettingChange{SettingScope: api.SettingScope{ProjectID: id, Environment: target}, Name: "CHANNEL", Kind: "text", Value: "machine-choice", Change: "machine"})
	set, err := h.service.ChangeVariableSet(h.actor, api.VariableSetChange{Action: "create", ProjectID: id, Name: "渠道"})
	if err != nil {
		t.Fatal(err)
	}
	layer := api.SettingScope{ProjectID: id, SetID: set.ID}
	item := publishSetting(t, h.projectLab, h.actor, api.SettingChange{SettingScope: layer, Name: "CHANNEL", Kind: "text", Value: "set-choice", Change: "layer"})
	collection := api.GraphEnvironmentSource{Kind: "set", SetID: set.ID, Revision: 2}
	in := api.GraphEnvironmentQuery{ProjectID: id, Environment: target, Sources: []api.GraphEnvironmentSource{file, collection}, Parameters: []api.GraphPort{{Name: "CHANNEL", Kind: "text", Setting: &item.SettingRef}}}
	view, err := h.svc.EnvironmentPreview(h.actor, in)
	if err != nil || len(view.Sources) != 2 || len(view.Layers) != 4 || view.Sources[0].Reference == "" || in.Sources[0].Reference != "" {
		t.Fatal("source pin", err)
	}
	if view.Layers[0].Kind != "target" || view.Layers[1].Kind != "file" || !slices.Equal(view.Layers[1].Keys, []string{"CHANNEL", "GITMODE"}) || view.Layers[2].Kind != "set" || view.Layers[3].Kind != "pinned" {
		t.Fatal("order", view.Layers)
	}
	raw, err := json.Marshal(view)
	if err != nil || strings.Contains(string(raw), "choice") || strings.Contains(string(raw), "locked") {
		t.Fatal("preview disclosed values")
	}
	// A branch advance does not change an existing source.
	commitSource(t, h.dir, "next")
	in.Sources = view.Sources
	again, err := h.svc.EnvironmentPreview(h.actor, in)
	if err != nil || !slices.Equal(again.Sources, view.Sources) {
		t.Fatal("frozen view", err)
	}
	other := h.workspace(t, "other")
	if _, err = h.svc.EnvironmentPreview(h.actor, api.GraphEnvironmentQuery{ProjectID: other.ProjectID, Sources: []api.GraphEnvironmentSource{collection}}); err == nil {
		t.Fatal("cross-project set")
	}
	if _, err = h.svc.EnvironmentPreview(h.actor, api.GraphEnvironmentQuery{ProjectID: other.ProjectID, Sources: []api.GraphEnvironmentSource{file}}); err == nil {
		t.Fatal("cross-project checkout")
	}
	_, member, _ := h.operator(t, "other-reader", "delivery.read", "delivery.checkout", "projects.read", "projects.settings")
	if _, err = h.svc.EnvironmentPreview(member, in); !errors.Is(err, access.ErrDenied) {
		t.Fatal("other actor", err)
	}
	for _, mutate := range []func(*api.GraphEnvironmentSource){
		func(v *api.GraphEnvironmentSource) { v.Path = "../.env" },
		func(v *api.GraphEnvironmentSource) { v.Path = "D:/test.env" },
		func(v *api.GraphEnvironmentSource) { v.Path = "/opt/app.env" },
		func(v *api.GraphEnvironmentSource) { v.Path = ".Git/config" },
		func(v *api.GraphEnvironmentSource) { v.Path = "unsafe.env" },
		func(v *api.GraphEnvironmentSource) { v.Path = "missing.env" },
		func(v *api.GraphEnvironmentSource) { v.Alias = "app/other" },
		func(v *api.GraphEnvironmentSource) { v.Commit = "main" },
		func(v *api.GraphEnvironmentSource) { v.Commit = strings.Repeat("c", 40) },
		func(v *api.GraphEnvironmentSource) { v.LockID = "" },
		func(v *api.GraphEnvironmentSource) { v.Reference = view.Sources[0].Reference; v.Path = "other.env" },
		func(v *api.GraphEnvironmentSource) { v.Reference = view.Sources[0].Reference + "x" },
		func(v *api.GraphEnvironmentSource) { v.SetID = set.ID },
	} {
		v := file
		mutate(&v)
		if result, err := h.svc.EnvironmentPreview(h.actor, api.GraphEnvironmentQuery{ProjectID: id, Sources: []api.GraphEnvironmentSource{v}}); err == nil || len(result.Sources) != 0 || len(result.Layers) != 0 {
			t.Fatal("accepted invalid source")
		}
	}
	publishSetting(t, h.projectLab, h.actor, api.SettingChange{SettingScope: layer, Name: "CHANNEL", Kind: "text", Value: "later", Base: item.SettingRef, Change: "update"})
	if _, err = h.svc.EnvironmentPreview(h.actor, in); !errors.Is(err, access.ErrConflict) {
		t.Fatal("set revision drift", err)
	}
}

func TestDeliveryEnvironmentGraphRevocation(t *testing.T) {
	h, file := environmentFixture(t)
	id := h.set.ProjectID
	view, err := h.svc.EnvironmentPreview(h.actor, api.GraphEnvironmentQuery{ProjectID: id, Sources: []api.GraphEnvironmentSource{file}})
	if err != nil {
		t.Fatal(err)
	}
	g := graphService(t, h.roleLab)
	g.CheckProject = h.service.CheckGraphProject
	g.CheckEnvironmentSources = h.svc.CheckEnvironmentSources
	seconds := "60"
	draft := graphSequence(api.GraphNode{ID: "wait", Type: "engine.wait", Version: 1, Inputs: []api.GraphInput{{Name: "seconds", Value: &seconds}}})
	draft.Nodes[0].Environment = []api.GraphEnvironmentSource{file}
	in := api.SaveGraph{Name: "locked", ProjectID: id, Draft: draft}
	if _, err = g.Save(h.actor, in); err == nil {
		t.Fatal("accepted unsigned member")
	}
	draft.Nodes[0].Environment = view.Sources
	for _, source := range []string{"GIT_PUSH", "SCHEDULE", "UPSTREAM", "API", "WEBHOOK", "FLOW_CALL"} {
		draft.Nodes[0].Sources = []string{"MANUAL", source}
		if _, err = g.Save(h.actor, in); err == nil {
			t.Fatal("allowed automatic entry", source)
		}
	}
	draft.Nodes[0].Sources = []string{"MANUAL"}
	in.ProjectID = ""
	if _, err = g.Save(h.actor, in); err == nil {
		t.Fatal("accepted unowned graph")
	}
	in.ProjectID = h.workspace(t, "other").ProjectID
	if _, err = g.Save(h.actor, in); err == nil {
		t.Fatal("accepted cross-project source")
	}
	in.ProjectID = id
	graph, err := g.Save(h.actor, in)
	if err != nil {
		t.Fatal(err)
	}
	in.ID, in.Revision, in.ProjectID = graph.ID, graph.Revision, ""
	checked, err := g.Preview(h.actor, in)
	if err != nil || checked.Plan == nil {
		t.Fatal(err, checked.Issues)
	}
	raw, _ := json.Marshal(checked.Plan)
	if strings.Contains(string(raw), "immutable-choice") || strings.Contains(string(raw), "GITMODE") {
		t.Fatal("values or keys in plan")
	}
	v, err := g.Publish(h.actor, api.PublishGraph{ID: graph.ID, Revision: graph.Revision, Digest: checked.Plan.Digest})
	if err != nil {
		t.Fatal(err)
	}
	start := api.StartGraph{GraphRef: api.GraphRef{ID: graph.ID, Version: v.Version}, Entry: "entry", Key: "frozen"}
	_, other, _ := h.operator(t, "different", "engine.read", "engine.run", "projects.read", "delivery.read", "delivery.checkout")
	if _, err = g.Start(other, start); !errors.Is(err, access.ErrDenied) {
		t.Fatal("other member started", err)
	}
	first, err := g.Start(h.actor, start)
	if err != nil || first.Status != "running" {
		t.Fatal("manual launch", err)
	}
	// Retain engine and project access, but withdraw checkout permission.
	h.bind(t, h.user, h.create(t, "runtime-only", "engine.read", "engine.run", "projects.read", "delivery.read"), domain.Whole)
	if err = h.s.Withdraw(h.admin, withdraw(h.role)); err != nil {
		t.Fatal(err)
	}
	start.Key = "revoked"
	if _, err = g.Start(h.actor, start); !errors.Is(err, access.ErrDenied) {
		t.Fatal("ran with revoked checkout", err)
	}
	w := work.NewWorker(h.bus)
	g.Register(w)
	w.OnError = func(err error) { t.Fatal(err) }
	h.now = h.now.Add(time.Minute)
	w.Cycle(h.actor)
	progress, err := g.Progress(h.actor, api.RunRef{ID: first.ID})
	if err != nil || progress.Run.Status != "cancelled" {
		t.Fatal("continued queued run", err, progress.Run.Status)
	}
}

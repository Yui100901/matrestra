//go:build delivery || containers || complete

package host

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"maps"
	"testing"

	"github.com/Yui100901/matrestra/api"
	ship "github.com/Yui100901/matrestra/internal/modules/delivery/app"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	relay "github.com/Yui100901/matrestra/internal/modules/delivery/runner"
	graphs "github.com/Yui100901/matrestra/internal/modules/engine/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/remote"
)

func TestDeliveryEnvironmentProductionStagesOnly(t *testing.T) {
	h := newTransfers(t, "production", "delivery.execute", "engine.create", "engine.edit", "engine.publish", "engine.read", "engine.run", "projects.manage", "projects.settings", "projects.settings_edit", "projects.automate", "ssh.read", "ssh.use")
	project := h.set.ProjectID
	g := graphService(t, h.roleLab)
	g.CheckProject = h.service.CheckGraphProject
	g.CheckEnvironmentSources = h.svc.CheckEnvironmentSources
	h.svc.Graph = g
	h.svc.ResolveSet = h.service.DeliverySet
	h.svc.Variables = func(_ context.Context, _ *sql.Tx, _ access.Subject, scope api.SettingScope) ([]api.Setting, error) {
		if scope.ProjectID != project || scope.Environment != h.target.Machine.Environment {
			return nil, access.ErrDenied
		}
		return []api.Setting{{Name: "REGION", Value: "west"}, {Name: "RETAINED", Value: "target-value"}}, nil
	}
	if err := h.svc.EnableEnvironmentFiles(h.keyFor(t, ship.EnvironmentKeyPurpose)); err != nil {
		t.Fatal(err)
	}
	if err := g.Install(graphs.Provider{Spec: domain.Deploy(), Handler: deployStep{h.svc}}); err != nil {
		t.Fatal(err)
	}
	g.Register(h.worker)
	h.worker.OnError = func(err error) { t.Error(err) }
	// The file overrides REGION. The following collection wins for CHANNEL.
	sha := commitSource(t, h.dir, "REGION=east-from-file\nCHANNEL=old-channel\n")
	lock, err := h.svc.Lock(h.actor, api.RepoRef{ProjectID: project, Revision: h.set.Revision})
	if err != nil {
		t.Fatal(err)
	}
	set, err := h.service.ChangeVariableSet(h.actor, api.VariableSetChange{Action: "create", ProjectID: project, Name: "Channel"})
	if err != nil {
		t.Fatal(err)
	}
	publishSetting(t, h.projectLab, h.actor, api.SettingChange{SettingScope: api.SettingScope{ProjectID: project, SetID: set.ID}, Name: "CHANNEL", Kind: "text", Value: "new-channel", Change: "source"})
	source, err := h.svc.EnvironmentPreview(h.actor, api.GraphEnvironmentQuery{ProjectID: project, Sources: []api.GraphEnvironmentSource{
		{Kind: "file", LockID: lock.ID, Alias: "app", Commit: sha, Path: "demo.txt"}, {Kind: "set", SetID: set.ID, Revision: 2},
	}})
	if err != nil {
		t.Fatal(err)
	}
	draft := deploymentChain(h.target)
	draft.Nodes[0].Environment = source.Sources
	saved, err := g.Save(h.actor, api.SaveGraph{Name: "deploy", ProjectID: project, Draft: draft})
	if err != nil {
		t.Fatal(err)
	}
	preview, err := g.Preview(h.actor, api.SaveGraph{ID: saved.ID, Revision: saved.Revision, Name: saved.Name, Draft: draft})
	if err != nil || preview.Plan == nil {
		t.Fatal(err, preview.Issues)
	}
	v, err := g.Publish(h.actor, api.PublishGraph{ID: saved.ID, Revision: saved.Revision, Digest: preview.Plan.Digest})
	if err != nil {
		t.Fatal(err)
	}
	expected := map[string]string{"REGION": "east-from-file", "CHANNEL": "new-channel", "RETAINED": "target-value"}
	body, _ := domain.EnvironmentFile(expected)
	var deployment string
	h.svc.Transfer = func(session remote.Session, r relay.Transfer) (relay.Receipt, error) {
		if r.Action == "stage" {
			if !maps.Equal(expected, r.Variables) || r.EnvironmentDigest != domain.EnvironmentDigest([]byte(body)) || r.EnvironmentSize != int64(len(body)) {
				t.Error("incorrect composed production environment")
			}
			deployment = r.ID
		} else if len(r.Variables) != 0 {
			t.Error("file content passed outside the stage phase")
		}
		return h.remote(session, r)
	}
	run, err := g.Start(h.actor, api.StartGraph{GraphRef: api.GraphRef{ID: saved.ID, Version: v.Version}, Entry: "entry", Key: "release", Inputs: []api.GraphValue{{Name: "file", Value: h.file.ID}}})
	if err != nil {
		t.Fatal(err)
	}
	for range 9 {
		h.worker.Cycle(t.Context())
	}
	detail, err := g.Progress(h.actor, api.RunRef{ID: run.ID})
	if err != nil || detail.Run.Status != "success" || h.sends != 1 || h.switches != 1 {
		t.Fatal("release", detail.Run.Status, h.sends, h.switches, err)
	}
	var snapshot []byte
	if err = h.db.Read().QueryRow("SELECT snapshot FROM delivery_deployments WHERE space_id=? AND id=?", h.space, deployment).Scan(&snapshot); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(detail)
	for _, value := range expected {
		if bytes.Contains(snapshot, []byte(value)) || bytes.Contains(raw, []byte(value)) {
			t.Fatal("plaintext in graph output or deployment plan")
		}
	}
	if !bytes.Contains(snapshot, []byte(source.Sources[0].Reference)) || !bytes.Contains(snapshot, []byte(set.ID)) {
		t.Fatal("lost source pins across phases")
	}
}

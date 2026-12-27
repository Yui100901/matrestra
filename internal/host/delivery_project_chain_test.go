//go:build delivery || containers || complete

package host

import (
	"crypto/rand"
	"strconv"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	graphs "github.com/Yui100901/matrestra/internal/modules/engine/app"
)

// Exercise the project-scoped engine and the real delivery worker. Only
// the remote SSH and filesystem boundary is supplied by the transfer lab.
func TestDeliveryProjectGraphDeploy(t *testing.T) {
	for _, stage := range []string{"test", "production"} {
		t.Run(stage, func(t *testing.T) { checkProjectDeployment(t, stage, true) })
	}
	t.Run("test role cannot publish to production", func(t *testing.T) { checkProjectDeployment(t, "production", false) })
}

func checkProjectDeployment(t *testing.T, stage string, allow bool) {
	permissions := []string{"engine.create", "engine.edit", "engine.publish", "engine.read", "engine.run", "projects.manage", "projects.automate", "ssh.read", "ssh.use"}
	if stage == "production" && allow {
		permissions = append(permissions, "delivery.execute")
	}
	h := newTransfers(t, stage, permissions...)
	g := graphService(t, h.roleLab)
	g.CheckProject = h.service.CheckGraphProject
	h.svc.Graph = g
	if err := g.Install(graphs.Provider{Spec: domain.Deploy(), Handler: deployStep{h.svc}}); err != nil {
		t.Fatal(err)
	}
	g.Register(h.worker)
	h.worker.OnError = func(err error) { t.Error(err) }
	target := h.target.ID + "@" + strconv.FormatInt(h.target.Revision, 10)
	d := graphSequence(api.GraphNode{ID: "deploy", Type: "delivery.deploy", Version: 1, Inputs: []api.GraphInput{
		{Name: "target", Value: &target}, {Name: "artifact", From: "entry", Port: "file"},
	}})
	d.Nodes[0].Parameters = []api.GraphPort{{Name: "file", Kind: "artifact", Required: true}}
	saved, err := g.Save(h.actor, api.SaveGraph{Name: "deliver app", ProjectID: h.target.ProjectID, Draft: d})
	if err != nil {
		t.Fatal("save", err)
	}
	preview, err := g.Preview(h.actor, api.SaveGraph{ID: saved.ID, Revision: saved.Revision, Name: saved.Name, Draft: d})
	if err != nil || preview.Plan == nil {
		t.Fatal("preview", preview.Issues, err)
	}
	graph, err := g.Publish(h.actor, api.PublishGraph{ID: saved.ID, Revision: saved.Revision, Digest: preview.Plan.Digest})
	if err != nil {
		t.Fatal("publish", err)
	}
	run, err := g.Start(h.actor, api.StartGraph{GraphRef: api.GraphRef{ID: saved.ID, Version: graph.Version}, Key: rand.Text(), Entry: "entry", Inputs: []api.GraphValue{{Name: "file", Value: h.file.ID}}})
	if err != nil {
		t.Fatal("start", err)
	}
	for range 3 {
		h.worker.Cycle(t.Context())
	}
	detail, err := g.Progress(h.actor, api.RunRef{ID: run.ID})
	if !allow {
		if err != nil || detail.Run.Status == "success" || h.sends != 0 || h.switches != 0 {
			t.Fatal("test grant reached production", detail.Run.Status, h.sends, h.switches, err)
		}
		return
	}
	if err != nil || detail.Run.Status != "success" || h.sends != 1 || h.switches != 1 {
		t.Fatal("execution", detail.Run.Status, h.sends, h.switches, err)
	}
	page, err := h.svc.Deployments(h.actor, api.DeploymentQuery{ProjectID: h.target.ProjectID})
	if err != nil || len(page.Items) != 1 || page.Items[0].Target.Stage != stage || page.Items[0].ReleaseID != "" || page.Items[0].RunID != run.ID || page.Items[0].Artifact.ID != h.file.ID {
		t.Fatal("deployment record", err)
	}
}

//go:build delivery || containers || complete

package host

import (
	"crypto/rand"
	"errors"
	relay "github.com/Yui100901/matrestra/internal/modules/delivery/runner"
	sshexec "github.com/Yui100901/matrestra/internal/platform/remote"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	graphs "github.com/Yui100901/matrestra/internal/modules/engine/app"
)

// Exercise the project-scoped engine and the real delivery worker. Only
// the remote SSH and filesystem boundary is supplied by the transfer lab.
func TestDeliveryProjectGraphDeploy(t *testing.T) {
	for _, stage := range []string{"test", "production"} {
		t.Run(stage, func(t *testing.T) { checkProjectDeployment(t, stage, true, false, false) })
	}
	t.Run("test role cannot publish to production", func(t *testing.T) { checkProjectDeployment(t, "production", false, false, false) })
}

func TestDeliveryProjectGraphMultiTarget(t *testing.T) {
	t.Run("complete", func(t *testing.T) { checkProjectDeployment(t, "test", true, true, false) })
	t.Run("first failure stops rollout", func(t *testing.T) { checkProjectDeployment(t, "test", true, true, true) })
}
func checkProjectDeployment(t *testing.T, stage string, allow, multi, fail bool) {
	permissions := []string{"engine.create", "engine.edit", "engine.publish", "engine.read", "engine.run", "projects.manage", "projects.automate", "ssh.read", "ssh.use"}
	if stage == "production" && allow {
		permissions = append(permissions, "delivery.execute")
	}
	h := newTransfers(t, stage, permissions...)
	g := graphService(t, h.roleLab)
	g.CheckProject = h.service.CheckGraphProject
	g.CheckServiceStart = h.svc.CheckServiceStart
	h.svc.Graph = g
	if err := g.Install(graphs.Provider{Spec: domain.Deploy(), Handler: deployStep{h.svc}}); err != nil {
		t.Fatal(err)
	}
	g.Register(h.worker)
	h.worker.OnError = func(err error) { t.Error(err) }
	targets := []api.DeployTarget{h.target}
	if multi {
		config := h.target.DeployConfig
		config.ID = ""
		config.Revision = 0
		config.Name = "第二实例"
		config.Service = "other"
		config.Machine.Target = "otherServer"
		config.Machine.Reference = "otherReference"
		next, err := h.svc.ApplyTarget(h.actor, api.TargetApply{Config: config})
		if err != nil {
			t.Fatal(err)
		}
		targets = append(targets, next)
		h.svc.Transfer = func(session sshexec.Session, r relay.Transfer) (relay.Receipt, error) {
			if fail && r.Action == "stage" {
				h.sends++
				return relay.Receipt{}, errors.New("unavailable")
			}
			if r.Action == "inspect" || r.Action == "observe" {
				h.state = api.DeployBaseline{Platform: "linux/amd64"}
			}
			return h.remote(session, r)
		}
	}
	d := deploymentChain(targets...)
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
	start := api.StartGraph{GraphRef: api.GraphRef{ID: saved.ID, Version: graph.Version}, Key: rand.Text(), Entry: "entry", Inputs: []api.GraphValue{{Name: "file", Value: h.file.ID}}}
	start.Service = &api.GraphServiceStart{ProjectID: h.target.ProjectID, TargetID: h.target.ID, Revision: h.target.Revision + 1}
	if _, err := g.Start(h.actor, start); err == nil {
		t.Fatal("changed target revision accepted")
	}
	start.Service.Revision--
	if !allow {
		if _, err := g.Start(h.actor, start); err == nil {
			t.Fatal("service link let test actor start a production graph")
		}
		start.Service = nil // Ordinary starts still verify the target at the step.
	}
	run, err := g.Start(h.actor, start)
	if err != nil {
		t.Fatal("start", err)
	}
	for range 9 {
		h.worker.Cycle(t.Context())
	}
	detail, err := g.Progress(h.actor, api.RunRef{ID: run.ID})
	if !allow {
		if err != nil || detail.Run.Status == "success" || h.sends != 0 || h.switches != 0 {
			t.Fatal("test grant reached production", detail.Run.Status, h.sends, h.switches, err)
		}
		return
	}
	if fail {
		if err != nil || detail.Run.Status == "success" || h.sends != 1 || h.switches != 0 {
			t.Fatal("advanced past failed target", detail.Run.Status, h.sends, h.switches, err)
		}
		query := api.DeliveryOverviewQuery{ProjectID: h.target.ProjectID, Environment: h.target.Machine.Environment}
		page, err := h.svc.Overview(h.actor, query)
		if err != nil || len(page.Deployments) != 1 || page.Deployments[0].Run == nil {
			t.Fatal("failed deployment handoff", page, err)
		}
		link := page.Deployments[0].Run
		if link.RunID != run.ID || link.GraphID != saved.ID || link.Version != graph.Version {
			t.Fatal("wrong published version", link)
		}
		_, reader, _ := h.operator(t, "readgraphs", "projects.read", "engine.read")
		links, err := g.ServiceLinks(reader, api.GraphServiceQuery{ProjectID: h.target.ProjectID, TargetIDs: []string{targets[1].ID, targets[0].ID}})
		if err != nil || len(links) != 2 || len(links[0].Entries) != 1 || links[0].Entries[0].ID != "entry" || links[0].TargetID != targets[1].ID || links[1].TargetID != targets[0].ID || links[0].Name != saved.Name || links[0].Version != graph.Version || !links[0].Published || links[0].Draft {
			t.Fatal("published graph for scoped reader", links, err)
		}
		_, viewer, _ := h.operator(t, "viewdeploy", "projects.read", "delivery.read", "delivery.artifacts")
		page, err = h.svc.Overview(viewer, query)
		if err != nil || len(page.Deployments) != 1 || page.Deployments[0].Run != nil {
			t.Fatal("graph leaked to a deployment-only viewer", page, err)
		}
		return
	}
	if err != nil || detail.Run.Status != "success" || h.sends != len(targets) || h.switches != len(targets) {
		t.Fatal("execution", detail.Run.Status, h.sends, h.switches, err)
	}
	page, err := h.svc.Deployments(h.actor, api.DeploymentQuery{ProjectID: h.target.ProjectID})
	if err != nil || len(page.Items) != len(targets) || page.Items[0].Target.Stage != stage || page.Items[0].RunID != run.ID || page.Items[0].Artifact.ID != h.file.ID {
		t.Fatal("deployment record", err)
	}
}

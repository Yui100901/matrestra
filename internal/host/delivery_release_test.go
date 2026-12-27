//go:build delivery || containers || complete

package host

import (
	"crypto/rand"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type graphReceipt struct {
	ID      string           `json:"id"`
	Targets []api.Deployment `json:"targets"`
}

func deploymentChain(targets ...api.DeployTarget) api.GraphDraft {
	draft := api.GraphDraft{Nodes: []api.GraphNode{{ID: "entry", Type: "engine.start", Version: 1, Sources: []string{"MANUAL"},
		Parameters: []api.GraphPort{{Name: "file", Kind: "artifact", Required: true}}}}}
	last := "entry"
	for i, target := range targets {
		id := "deploy" + strconv.Itoa(i+1)
		binding := target.ID + "@" + strconv.FormatInt(target.Revision, 10)
		draft.Nodes = append(draft.Nodes, api.GraphNode{ID: id, Type: "delivery.deploy", Version: 1,
			Inputs: []api.GraphInput{{Name: "target", Value: &binding}, {Name: "artifact", From: "entry", Port: "file"}}})
		draft.Edges = append(draft.Edges, api.GraphEdge{From: last, To: id})
		last = id
	}
	draft.Nodes = append(draft.Nodes, api.GraphNode{ID: "end", Type: "engine.end", Version: 1})
	draft.Edges = append(draft.Edges, api.GraphEdge{From: last, To: "end"})
	return draft
}

// The same artifact may be selected again for recovery. A failed health
// check must stop the chain before the next machine starts.
func (b *buildLab) runDeployment(t *testing.T, file, want string, targets ...api.DeployTarget) graphReceipt {
	t.Helper()
	detail := b.run(t, deploymentChain(targets...), api.GraphValue{Name: "file", Value: file})
	if detail.Run.Status != want {
		t.Fatal("graph", detail.Run.Status, want)
	}
	result := graphReceipt{ID: detail.Run.ID}
	page, err := b.svc.Deployments(b.actor, api.DeploymentQuery{ProjectID: targets[0].ProjectID})
	if err != nil {
		t.Fatal(err)
	}
	rows := map[string]api.Deployment{}
	for _, v := range page.Items {
		if v.RunID != detail.Run.ID {
			continue
		}
		if v.Artifact.ID != file || rows[v.Target.ID].ID != "" {
			t.Fatal("unexpected graph output", v.ID)
		}
		rows[v.Target.ID] = v
	}
	for i, dst := range targets {
		v := rows[dst.ID]
		if v.ID == "" || v.Target.Revision != dst.Revision {
			t.Fatal("missing deployment", dst.ID)
		}
		result.Targets = append(result.Targets, v)
		t.Log("graph", v.RunID, "target", v.ID, v.Status, v.Phase, v.Before.Slot, v.After.Slot, v.After.Digest)
		if v.Status != "success" {
			if want != "failed" || i != 0 || v.Reason != "health_failed" {
				t.Fatal("unexpected failure", v)
			}
			break
		}
	}
	if len(rows) != len(result.Targets) {
		t.Fatal("deployment after chain stopped")
	}
	return result
}

func TestOptInP4Release(t *testing.T) {
	b := newBuildLab(t, []string{"build", "test", "prod1", "prod2"}, "delivery.artifacts", "delivery.deploy", "delivery.targets", "delivery.execute")
	b.policy("prod1", "production", "/usr/local/bin/check-release")
	b.policy("prod2", "production", "/usr/local/bin/check-release")
	service := "app" + strings.ToLower(rand.Text())
	one, two := b.target(t, "prod1", service), b.target(t, "prod2", service)
	p := b.profile(t, api.BuildProfile{Name: "生产样例", Products: []api.BuildProduct{{Name: "app", Kind: "file", Path: "app"}}, Script: "cp src/demo.txt app"})
	shaA := commitSource(t, b.dir, "A")
	a := b.products(t, p)[0]
	if _, err := b.svc.PreviewDeploy(b.actor, deployInput(one, a)); !errors.Is(err, access.ErrDenied) {
		t.Fatal("test path reached production", err)
	}
	first := b.runDeployment(t, a.ID, "success", one, two)
	if a.Pins[0].Commit != shaA || !first.Targets[1].Healthy || b.readCurrent(t, "prod1", service, "") != "A" || b.readCurrent(t, "prod2", service, "") != "A" {
		t.Fatal("first release")
	}
	shaB := commitSource(t, b.dir, "B")
	bad := b.products(t, p)[0]
	paused := b.runDeployment(t, bad.ID, "failed", one, two)
	if bad.Pins[0].Commit != shaB || paused.Targets[0].Reason != "health_failed" || len(paused.Targets) != 1 || b.readCurrent(t, "prod1", service, "") != "B" || b.readCurrent(t, "prod2", service, "") != "A" {
		t.Fatal("batch did not pause")
	}
	restored := b.runDeployment(t, a.ID, "success", one)
	d := restored.Targets[0]
	if d.Before.Slot != paused.Targets[0].ID || d.Before.Digest != bad.Digest || d.After.Digest != a.Digest || d.Artifact.BuildID != a.BuildID || d.Artifact.RunID != a.RunID || b.readCurrent(t, "prod1", service, "") != "A" || b.readCurrent(t, "prod2", service, "") != "A" {
		t.Fatal("not restored")
	}
	// A link to a single deployment must retain its historical evidence
	// after a newer release changes the same machine's active slot.
	for _, release := range []graphReceipt{first, paused, restored} {
		original := release.Targets[0]
		got, err := b.svc.InspectDeployment(b.actor, api.DeployRef{ProjectID: one.ProjectID, ID: original.ID})
		if err != nil || got.RunID != release.ID || got.ID != original.ID || got.Artifact.BuildID != original.Artifact.BuildID ||
			got.Target.Fingerprint != b.machines["prod1"].binding.Trusted.Fingerprint || got.Target.PolicyRevision != one.PolicyRevision ||
			got.Before != original.Before || got.After != original.After || got.Status != original.Status || got.Reason != original.Reason {
			t.Fatal("single deployment lost original release evidence", original.ID, err)
		}
	}
	t.Log("commits", shaA, shaB, "builds", a.BuildID, bad.BuildID, "rollback build", d.Artifact.BuildID)
}

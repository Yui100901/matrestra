package host

import (
	"testing"

	"github.com/Yui100901/matrestra/api"
)

// Exercise the graph shape emitted by the Compose preset through the regular
// worker. The lab connector verifies the SSH target and the lease before
// handing control to its in-memory Docker fixture.
func TestContainerGraphComposePreset(t *testing.T) {
	t.Run("executable", func(t *testing.T) {
		h := newContainerLab(t, "test")
		h.executable(t, []byte("executable"))
		testComposeConsumers(t, h, containerNode(h.source, "build", literalInput("artifact", h.file.ID)))
	})
	t.Run("dockerfile", func(t *testing.T) {
		h := newContainerLab(t, "test")
		h.directoryArtifact(t, "FROM scratch\nCOPY data /data\n")
		testComposeConsumers(t, h, dockerfileNode(h, "Custom"))
	})
}

func testComposeConsumers(t *testing.T, h *containerLab, build api.GraphNode) {
	t.Helper()
	build.ID = "image"
	deploy := func(id, name string, target api.ContainerTarget) api.GraphNode {
		n := containerNode(target, "deploy", api.GraphInput{Name: "image", From: build.ID, Port: "image"}, literalInput("name", name))
		n.ID = id
		return n
	}
	first := deploy("docker1", "app-queue-1", h.source)
	second := deploy("docker2", "app-web-1", h.source)
	run := h.runContainers(t, build, first, second)
	if run.Run.Status != "success" || h.runtime.deployments != 2 {
		t.Fatalf("two health-checked consumers of the same build: %s, %d deployments", run.Run.Status, h.runtime.deployments)
	}
	history, err := h.service.List(h.actor, api.ContainerQuery{ProjectID: h.source.ProjectID})
	if err != nil || len(history.Items) != 3 {
		t.Fatal("expected one build and two deployments", err)
	}
	for _, item := range history.Items {
		if item.State != "success" || item.Image != fixtureImage().Pin("linux/amd64").ID || item.RunID != run.Run.ID {
			t.Fatalf("missing receipt for %s", item.Kind)
		}
	}

	// An unavailable dependency must stop later consumers, even though the
	// subsequent node has an independently valid image and target.
	stale := h.source
	stale.Revision++
	failed := h.runContainers(t, build, deploy("docker1", "new-queue", stale), deploy("docker2", "new-web", h.source))
	if failed.Run.Status == "success" || h.runtime.deployments != 2 {
		t.Fatalf("stale target allowed a deployment: %s, %d", failed.Run.Status, h.runtime.deployments)
	}
}

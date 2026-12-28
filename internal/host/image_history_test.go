package host

import (
	"context"
	"errors"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	docker "github.com/Yui100901/matrestra/internal/modules/containers/engine"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func (f *dockerFixture) ImageHistory(_ context.Context, id string) ([]docker.ImageLayer, error) {
	if id != fixtureImage().Pin("linux/amd64").ID {
		return nil, docker.ErrMissing
	}
	n := int64(0)
	entries := []docker.ImageLayer{{ID: id, Created: 1700000000, Size: &n}}
	return append(entries, make([]docker.ImageLayer, 50)...), nil
}

func TestImageHistoryAndProjectBuildOrigins(t *testing.T) {
	h := newContainerLab(t, "test")
	h.executable(t, []byte("verified original"))
	run := h.runContainers(t, containerNode(h.source, "build", literalInput("artifact", h.file.ID)))
	if run.Run.Status != "success" {
		t.Fatal(run.Run.Status)
	}
	q := api.ImageHistoryQuery{Target: h.destination, Image: fixtureImage().Pin("linux/amd64").ID}
	history, err := h.service.ImageHistory(h.actor, q)
	if err != nil || !history.More || len(history.Layers) != 50 || history.Layers[0].CreatedAt != 1700000000000 || history.Layers[0].Bytes == nil {
		t.Fatal("first history page", err)
	}
	q.Offset = 50
	history, err = h.service.ImageHistory(h.actor, q)
	if err != nil || history.More || len(history.Layers) != 1 || history.Layers[0].Bytes != nil {
		t.Fatal("second history page", err)
	}
	q.Offset = 0
	origins, err := h.service.ImageBuildOrigins(h.actor, q)
	if err != nil || len(origins.Items) != 1 || origins.More {
		t.Fatal("origins", len(origins.Items), err)
	}
	o := origins.Items[0]
	if o.ArtifactID != h.file.ID || o.RunID != run.Run.ID || o.Graph.ID != run.Run.GraphID || o.Digest != domain.Sum([]byte("verified original")) || o.Platform != "linux/amd64" {
		t.Fatal("unrelated origin")
	}
	if _, err = h.service.ImageBuildOrigins(h.reviewer, q); err == nil {
		t.Fatal("read links without host grants")
	}
	if _, err = h.service.ImageHistory(h.reviewer, q); err == nil {
		t.Fatal("read history without host grants")
	}
	bad := q
	bad.Image = "demo:latest"
	if _, err = h.service.ImageHistory(h.actor, bad); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("mutable tag", err)
	}
	bad = q
	bad.Target.ProjectID += "other"
	if _, err = h.service.ImageBuildOrigins(h.actor, bad); err == nil {
		t.Fatal("project mismatch")
	}
	h.service.Policies[0].Engine = "changed-source"
	if origins, err = h.service.ImageBuildOrigins(h.actor, q); err != nil || len(origins.Items) > 0 {
		t.Fatal("stale source binding", err)
	}
}

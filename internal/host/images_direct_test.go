package host

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	docker "github.com/Yui100901/matrestra/internal/modules/containers/engine"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Exercise approval and job dispatch without depending on a graph or a daemon.
func TestContainerDirectImageTransfer(t *testing.T) {
	h := newStagedContainerLab(t, "test", "production")
	pin := fixtureImage().Pin("linux/amd64")
	export := api.ContainerPreview{Target: h.source, Kind: "export", Image: pin.ID, Reason: "release"}
	if _, err := h.service.Preview(h.reviewer, export); !errors.Is(err, access.ErrDenied) {
		t.Fatal("read-only reviewer allowed to export", err)
	}
	v, err := h.service.Preview(h.actor, export)
	if err != nil || !slices.Equal(v.Actions, []string{"execute"}) {
		t.Fatal("preview", err, v.Actions)
	}
	h.apply(t, v, h.actor, "execute")
	h.worker.Cycle(t.Context())
	from := h.get(t, v.ID)
	if from.State != "success" || from.PackageID != v.ID || !domain.Digest(from.Digest) || from.Manifest != pin.Manifest || from.Bytes <= 0 || from.RunID != "" {
		t.Fatal("export", from.State, from.Outcome)
	}
	to, err := h.service.Preview(h.actor, api.ContainerPreview{Target: h.destination, Kind: "import", PackageID: from.ID, Reason: "import"})
	if err != nil || to.OriginEngine != from.Host.Engine || to.Image != pin.ID || to.Digest != from.Digest || !slices.Equal(to.Actions, []string{"request"}) {
		t.Fatal("import", err, to.State, to.Actions)
	}
	pending := h.apply(t, to, h.actor, "request")
	rejected := api.ContainerDecision{ContainerRef: pending.ContainerRef, Action: "approve", Comment: "self"}
	if _, err = h.service.PreviewDecision(h.actor, rejected); !errors.Is(err, access.ErrDenied) {
		t.Fatal("self approval", err)
	}
	reviews, err := h.service.ContainerReviews(h.reviewer, api.ReviewQuery{})
	if err != nil || len(reviews.Items) != 1 || reviews.Items[0].ID != pending.ID || !reviews.Items[0].CanApprove {
		t.Fatal("approval queue", err, reviews)
	}
	approved := h.apply(t, pending, h.reviewer, "approve")
	h.apply(t, h.get(t, approved.ID), h.actor, "execute")
	h.worker.Cycle(t.Context())
	done := h.get(t, to.ID)
	if done.State != "success" || done.Image != pin.ID || done.Manifest != pin.Manifest || h.runtime.imports != 1 || h.runtime.deployments != 0 {
		t.Fatal("import receipt", done.State, done.Outcome, h.runtime.imports)
	}
	// Production material must not be redistributed to a test daemon.
	export.Target = h.destination
	prod, err := h.service.Preview(h.actor, export)
	if err != nil {
		t.Fatal(err)
	}
	h.apply(t, h.apply(t, prod, h.actor, "request"), h.reviewer, "approve")
	h.apply(t, h.get(t, prod.ID), h.actor, "execute")
	h.worker.Cycle(t.Context())
	if h.get(t, prod.ID).State != "success" {
		t.Fatal("production export failed")
	}
	if _, err = h.service.Preview(h.actor, api.ContainerPreview{Target: h.source, Kind: "import", PackageID: prod.ID, Reason: "backflow"}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("production package leaked", err)
	}
}

func (f *dockerFixture) PreviewDeploy(_ context.Context, t docker.Target) (docker.Receipt, error) {
	if t.Digest != fixtureImage().Pin("linux/amd64").ID || t.Name == "app" {
		return docker.Receipt{}, docker.ErrConflict
	}
	return docker.Receipt{Image: t.Digest, Configuration: domain.Sum([]byte("runtime"))}, nil
}
func TestContainerDirectDeploy(t *testing.T) {
	h := newStagedContainerLab(t, "test", "production")
	v := api.ContainerPreview{Kind: "deploy", Target: h.destination, Name: "orders", Image: fixtureImage().Pin("linux/amd64").ID, Reason: "deploy"}
	if _, err := h.service.Preview(h.actor, v); !errors.Is(err, access.ErrDenied) {
		t.Fatal("production accepted", err)
	}
	v.Target = h.source
	v.Name = "app"
	if _, err := h.service.Preview(h.actor, v); !errors.Is(err, access.ErrConflict) {
		t.Fatal("existing container accepted", err)
	}
	v.Name = "orders"
	plan, err := h.service.Preview(h.actor, v)
	if err != nil || plan.Name != v.Name || plan.Image != v.Image || h.runtime.deployments != 0 {
		t.Fatal("preview", err)
	}
	h.apply(t, plan, h.actor, "execute")
	h.worker.Cycle(t.Context())
	done := h.get(t, plan.ID)
	if done.State != "success" || done.Image != v.Image || done.Health != "healthy" || done.ContainerID == "" || h.runtime.deployments != 1 {
		t.Fatal("deployment failed", done.State, done.Outcome)
	}
}

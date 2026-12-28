package host

import (
	"context"
	"errors"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	docker "github.com/Yui100901/matrestra/internal/modules/containers/engine"
	iam "github.com/Yui100901/matrestra/internal/modules/iam/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func (f *dockerFixture) InspectImage(_ context.Context, id string) (docker.ImageInfo, error) {
	if !domain.Digest(id) {
		return docker.ImageInfo{}, domain.ErrImage
	}
	return docker.ImageInfo{ID: id, OS: "linux", Architecture: "amd64", Size: 8192}, nil
}

func defineImageProduct(t *testing.T, h *containerLab) api.ProductDefinition {
	t.Helper()
	h.bind(t, h.user, h.create(t, "register project products", "delivery.read", "delivery.artifacts", "delivery.configure"), iam.Whole)
	value := api.ProductDefinition{ProjectID: h.source.ProjectID, Product: api.BuildProduct{Name: "app", Kind: "image"}}
	product, err := h.svc.ApplyProductDefinition(h.actor, value)
	if err != nil || product.Revision != 1 {
		t.Fatal("register product", err)
	}
	return product
}

func TestImageProductVersions(t *testing.T) {
	for _, kind := range []string{"build", "dockerfile"} {
		t.Run(kind, func(t *testing.T) {
			h := newContainerLab(t, "test")
			var build api.GraphNode
			if kind == "build" {
				h.executable(t, []byte("app"))
				build = containerNode(h.source, kind, literalInput("artifact", h.file.ID))
			} else {
				h.directoryArtifact(t, "FROM scratch\nCOPY data /data\n")
				build = dockerfileNode(h, "Custom")
			}
			def := defineImageProduct(t, h)
			wrong := def
			wrong.Product.Path = "dir"
			if _, err := h.svc.ApplyProductDefinition(h.actor, wrong); !errors.Is(err, access.ErrInvalid) {
				t.Fatal("image has a path", err)
			}
			wrong.Product.Kind = "file"
			if _, err := h.svc.ApplyProductDefinition(h.actor, wrong); !errors.Is(err, access.ErrConflict) {
				t.Fatal("changed kind", err)
			}
			record := containerNode(h.source, "record", literalInput("product", "app@1"), api.GraphInput{Name: "image", From: build.ID, Port: "image"})
			run := h.runContainers(t, build, record)
			if run.Run.Status != "success" {
				t.Fatal("record", run.Run.Status, run.Steps)
			}
			query := api.ImageProductQuery{ProjectID: def.ProjectID, Name: "app"}
			history, err := h.service.ImageProductVersions(h.actor, query)
			if err != nil || len(history.Items) != 1 {
				t.Fatal("history", err, len(history.Items))
			}
			version := history.Items[0]
			if !domain.Digest(version.Image) || version.Name != "app" || version.Bytes != 8192 || version.Registration.BuiltBy == "" || version.Registration.PushedBy != "" || version.RunID != run.Run.ID {
				t.Fatal("missing version metadata")
			}
			source := h.get(t, version.Registration.BuiltBy)
			if source.Kind != kind || source.Image != version.Image || source.ArtifactID != h.file.ID {
				t.Fatal("incorrect source")
			}
			query.ID = version.ID
			if page, err := h.service.ImageProductVersions(h.reviewer, query); err != nil || len(page.Items) != 0 {
				t.Fatal("graph reader required", err)
			}
			if page, err := h.service.ImageProductVersions(h.actor, query); err != nil || len(page.Items) != 1 {
				t.Fatal("version detail", err)
			}
			fake := containerNode(h.source, "record", literalInput("product", "app@1"), literalInput("image", version.Image))
			if r := h.runContainers(t, fake); r.Run.Status == "success" {
				t.Fatal("forged receipt from a literal")
			}
			other := containerNode(h.destination, "record", literalInput("product", "app@1"), api.GraphInput{Name: "image", From: build.ID, Port: "image"})
			if r := h.runContainers(t, build, other); r.Run.Status == "success" {
				t.Fatal("wrong engine")
			}
			def.Description = "new description"
			if _, err := h.svc.ApplyProductDefinition(h.actor, def); err != nil {
				t.Fatal(err)
			}
			if r := h.runContainers(t, build, record); r.Run.Status == "success" {
				t.Fatal("used outdated definition")
			}
			if page, err := h.service.ImageProductVersions(h.actor, api.ImageProductQuery{ProjectID: def.ProjectID}); err != nil || len(page.Items) != 1 {
				t.Fatal("old version was lost", err)
			}
			h.service.Policies[0].Engine = "replacement"
			if page, err := h.service.ImageProductVersions(h.actor, query); err != nil || len(page.Items) != 0 {
				t.Fatal("stale host binding", err)
			}
		})
	}
}

package host

import (
	"archive/tar"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"maps"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	docker "github.com/Yui100901/matrestra/internal/modules/containers/engine"
	files "github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func (h *containerLab) directoryArtifact(t *testing.T, recipe string) {
	t.Helper()
	c := files.Content{Files: []files.File{
		{Path: "app", Directory: true}, {Path: "app/.dockerignore", Data: []byte("private\n")},
		{Path: "app/Custom", Data: []byte(recipe)}, {Path: "app/data", Data: []byte("sample")},
		{Path: "app/private", Data: []byte("excluded")}, {Path: "other", Data: []byte("unrelated")},
	}}
	var b bytes.Buffer
	if err := c.Encode(&b); err != nil {
		t.Fatal(err)
	}
	m, err := files.Inspect(&b, "directory", nil)
	if err != nil {
		t.Fatal(err)
	}
	c.Digest = m.Digest
	if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		var metadata []byte
		if err := tx.QueryRowContext(ctx, "SELECT metadata FROM delivery_artifacts WHERE id=?", h.file.ID).Scan(&metadata); err != nil {
			return err
		}
		var v api.Artifact
		if json.Unmarshal(metadata, &v) != nil {
			return access.ErrInvalid
		}
		v.Digest, v.Bytes, v.Entries, v.Executable, v.Product.Kind = m.Digest, m.Bytes, m.Entries, false, "directory"
		metadata, _ = json.Marshal(v)
		content, _ := json.Marshal(c)
		_, err := tx.ExecContext(ctx, "UPDATE delivery_artifacts SET digest=?,metadata=?,content=? WHERE id=?", v.Digest, metadata, content, h.file.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func (f *dockerFixture) BuildDockerfile(ctx context.Context, input *domain.BuildContext, platform string, emit func(string) error) (string, error) {
	if platform != "linux/amd64" || input.Dockerfile != "Custom" || input.Entries != 3 {
		return "", domain.ErrImage
	}
	f.args = maps.Clone(input.Arguments)
	r, err := input.Open(ctx)
	if err != nil {
		return "", err
	}
	tr := tar.NewReader(r)
	var recipe string
	for {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil || header.Name != "Custom" && header.Name != "data" && header.Name != ".dockerignore" {
			return "", domain.ErrImage
		}
		if header.Name == "Custom" {
			b, err := io.ReadAll(tr)
			if err != nil {
				return "", err
			}
			recipe = string(b)
		}
	}
	if err := emit("步骤 1/2 · FROM"); err != nil {
		return "", err
	}
	switch recipe {
	case "failure":
		return "", docker.ErrBuildFailed
	case "lost":
		return "", docker.ErrReply
	case "FROM scratch\nCOPY data /data\n":
		return fixtureImage().Pin(platform).ID, nil
	}
	return "", domain.ErrImage
}

func dockerfileNode(h *containerLab, name string) api.GraphNode {
	return containerNode(h.source, "dockerfile", literalInput("artifact", h.file.ID), literalInput("context", "app"), literalInput("dockerfile", name))
}

func TestContainerDockerfileGraph(t *testing.T) {
	h := newContainerLab(t, "test")
	h.directoryArtifact(t, "FROM scratch\nCOPY data /data\n")
	run := h.runContainers(t, dockerfileNode(h, "Custom"),
		containerNode(h.source, "export", api.GraphInput{Name: "image", From: "dockerfile", Port: "image"}))
	if run.Run.Status != "success" {
		t.Fatal(run.Run.Status, run.Steps)
	}
	page, err := h.service.List(h.actor, api.ContainerQuery{ProjectID: h.source.ProjectID})
	if err != nil || len(page.Items) != 2 {
		t.Fatal(err, len(page.Items))
	}
	var o api.ContainerOperation
	for _, item := range page.Items {
		if item.Kind == "dockerfile" {
			o = item
		}
	}
	if o.ArtifactID != h.file.ID || o.Dockerfile == nil || o.Dockerfile.Entries != 3 || o.Bytes <= 0 || !domain.Digest(o.Dockerfile.ContextDigest) ||
		!domain.Digest(o.Dockerfile.FileDigest) || !domain.Digest(o.Digest) || !strings.Contains(strings.Join(o.Dockerfile.Log, "\n"), "步骤 1/2") {
		t.Fatal("missing authorized Dockerfile receipt", o)
	}
	origins, err := h.service.ImageBuildOrigins(h.actor, api.ImageHistoryQuery{Target: h.source, Image: o.Image})
	if err != nil || len(origins.Items) != 1 || origins.Items[0].OperationID != o.ID || origins.Items[0].ArtifactID != o.ArtifactID {
		t.Fatal("missing directory provenance", err, len(origins.Items))
	}
	page, err = h.service.List(h.reviewer, api.ContainerQuery{ProjectID: h.source.ProjectID, ID: o.ID})
	if err == nil && len(page.Items) != 0 && (page.Items[0].Dockerfile != nil || page.Items[0].ArtifactID != "") {
		t.Fatal("directory or build log exposed to reviewer")
	}
	h.service.Policies[0].Revision++
	h.service.Policies[0].Engine = "changed-engine"
	if v := h.get(t, o.ID); v.Dockerfile != nil {
		t.Fatal("previous engine receipt exposed")
	}
}

func TestContainerDockerfileFailures(t *testing.T) {
	for _, tc := range []struct{ recipe, file, state string }{
		{"failure", "Custom", "failed"}, {"lost", "Custom", "review"}, {"missing", "NoFile", "failed"},
	} {
		t.Run(tc.recipe, func(t *testing.T) {
			h := newContainerLab(t, "test")
			h.directoryArtifact(t, tc.recipe)
			run := h.runContainers(t, dockerfileNode(h, tc.file))
			page, err := h.service.List(h.actor, api.ContainerQuery{ProjectID: h.source.ProjectID})
			if err != nil || run.Run.Status == "success" || len(page.Items) != 1 || page.Items[0].State != tc.state || page.Items[0].Image != "" {
				t.Fatal("ambiguous build result", err, run.Run.Status, page.Items)
			}
		})
	}
}

func TestContainerDockerfileRequiresDirectoryAndValidPaths(t *testing.T) {
	h := newContainerLab(t, "test")
	if h.runContainers(t, dockerfileNode(h, "Custom")).Run.Status == "success" {
		t.Fatal("accepted non-directory")
	}
	h.directoryArtifact(t, "FROM scratch\nCOPY data /data\n")
	if h.runContainers(t, dockerfileNode(h, "../Custom")).Run.Status == "success" {
		t.Fatal("accepted traversal")
	}
	page, err := h.service.List(h.actor, api.ContainerQuery{ProjectID: h.source.ProjectID})
	if err != nil || len(page.Items) != 0 {
		t.Fatal("unexpected operation", err)
	}
}

package host

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	docker "github.com/Yui100901/matrestra/internal/modules/containers/engine"
	files "github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func (f *dockerFixture) Build(ctx context.Context, input docker.Executable, sha, platform string) (string, error) {
	var b bytes.Buffer
	if input.Write == nil || input.Write(ctx, &b) != nil || int64(b.Len()) != input.Size || domain.Sum(b.Bytes()) != sha || platform != "linux/amd64" {
		return "", domain.ErrImage
	}
	return fixtureImage().Pin(platform).ID, nil
}
func (f *dockerFixture) Export(_ context.Context, id string) (domain.Image, error) {
	img := fixtureImage()
	if img.Pin("linux/amd64").ID != id {
		return domain.Image{}, domain.ErrImage
	}
	return img, nil
}
func (f *dockerFixture) Import(_ context.Context, img domain.Image, p domain.Pin) error {
	f.imports++
	return img.Verify(p)
}
func (f *dockerFixture) LocalID(_ context.Context, p domain.Pin) (string, error) {
	return p.ID, nil
}
func (f *dockerFixture) Deploy(_ context.Context, t docker.Target, lookup bool) (docker.Receipt, error) {
	if !lookup {
		f.deployments++
	}
	if t.Digest != fixtureImage().Pin("linux/amd64").ID {
		return docker.Receipt{}, domain.ErrImage
	}
	return docker.Receipt{Image: t.Digest, Container: strings.Repeat("a", 64), Health: "healthy"}, nil
}

func (h *containerLab) executable(t *testing.T, data []byte) {
	t.Helper()
	err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		var meta, content []byte
		if err := tx.QueryRowContext(ctx, "SELECT metadata,content FROM delivery_artifacts WHERE id=?", h.file.ID).Scan(&meta, &content); err != nil {
			return err
		}
		var v api.Artifact
		var c files.Content
		if json.Unmarshal(meta, &v) != nil || json.Unmarshal(content, &c) != nil {
			return access.ErrInvalid
		}
		v.Executable, c.Files[0].Executable = true, true
		v.Digest, v.Bytes = strings.TrimPrefix(domain.Sum(data), "sha256:"), int64(len(data))
		c.Digest, c.Files[0].Data = v.Digest, data
		meta, _ = json.Marshal(v)
		content, _ = json.Marshal(c)
		_, err := tx.ExecContext(ctx, "UPDATE delivery_artifacts SET digest=?,metadata=?,content=? WHERE id=?", v.Digest, meta, content, h.file.ID)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func literalInput(name, value string) api.GraphInput {
	return api.GraphInput{Name: name, Value: &value}
}
func containerNode(loc api.ContainerTarget, kind string, args ...api.GraphInput) api.GraphNode {
	inputs := []api.GraphInput{literalInput("project", loc.ProjectID), literalInput("target", fmt.Sprintf("%s@%d", loc.TargetID, loc.Revision)), literalInput("platform", "linux/amd64")}
	return api.GraphNode{ID: kind, Type: "containers." + kind, Version: 1, Inputs: append(inputs, args...)}
}
func (h *containerLab) runContainers(t *testing.T, nodes ...api.GraphNode) api.RunDetail {
	t.Helper()
	draft := api.GraphDraft{Nodes: []api.GraphNode{{ID: "start", Type: "engine.start", Version: 1, Sources: []string{"MANUAL"}}}}
	for _, n := range append(nodes, api.GraphNode{ID: "done", Type: "engine.end", Version: 1}) {
		draft.Edges = append(draft.Edges, api.GraphEdge{From: draft.Nodes[len(draft.Nodes)-1].ID, To: n.ID})
		draft.Nodes = append(draft.Nodes, n)
	}
	ref := publishGraph(t, h.graphs, h.actor, draft)
	start, err := h.graphs.Start(h.actor, api.StartGraph{GraphRef: ref, Entry: "start", Key: rand.Text()})
	if err != nil {
		t.Fatal(err)
	}
	for range 15 {
		h.worker.Cycle(t.Context())
		d, err := h.graphs.Progress(h.actor, api.RunRef{ID: start.ID})
		if err != nil {
			t.Fatal(err)
		}
		if d.Run.Status != "running" {
			return d
		}
	}
	t.Fatal("unfinished graph")
	return api.RunDetail{}
}

func TestContainerGraphScopeAndPins(t *testing.T) {
	h := newContainerLab(t, "test")
	visible := func() int {
		catalog, err := h.graphs.Catalog(h.actor)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, spec := range catalog {
			if spec.Provider == "containers" {
				n++
			}
		}
		return n
	}
	if visible() != len(domain.Steps()) {
		t.Fatal("missing optional steps")
	}
	h.activate(t, "containers", false)
	if visible() != 0 {
		t.Fatal("disabled steps visible")
	}
	if _, err := h.service.Inventory(h.actor, h.source); err == nil {
		t.Fatal("disabled module executed")
	}
	h.activate(t, "containers", true)
	if _, err := h.service.Inventory(h.admin, h.source); err == nil {
		t.Fatal("administrator without grants")
	}
	wrong := h.source
	wrong.ProjectID = rand.Text()
	if _, err := h.service.Inventory(h.actor, wrong); err == nil {
		t.Fatal("wrong project")
	}
	if inv, err := h.service.Inventory(h.actor, h.source); err != nil || len(inv.Containers) != 1 {
		t.Fatal("inventory", err)
	}
	h.executable(t, []byte("abc"))
	from := func(name, step string) api.GraphInput { return api.GraphInput{Name: name, From: step, Port: name} }
	run := h.runContainers(t,
		containerNode(h.source, "build", literalInput("artifact", h.file.ID)),
		containerNode(h.source, "export", from("image", "build")),
		containerNode(h.destination, "import", from("package", "export")),
		containerNode(h.destination, "deploy", from("image", "import"), literalInput("name", "demo")))
	if run.Run.Status != "success" || h.runtime.imports != 1 || h.runtime.deployments != 1 {
		t.Fatal(run.Run.Status, run.Steps)
	}
	// Graph progress intentionally hides intermediate outputs. Verify the
	// authenticated project journal and the actual consumers instead.
	history, err := h.service.List(h.actor, api.ContainerQuery{ProjectID: h.source.ProjectID})
	if err != nil || len(history.Items) != 4 {
		t.Fatal("image records", err)
	}
	for _, item := range history.Items {
		if item.RunID != run.Run.ID || item.State != "success" || item.Image != fixtureImage().Pin("linux/amd64").ID {
			t.Fatal(item.Kind, item.State)
		}
	}
	bad := h.runContainers(t, containerNode(h.source, "deploy", literalInput("image", "moved:latest"), literalInput("name", "other")))
	if bad.Run.Status == "success" || h.runtime.deployments != 1 {
		t.Fatal("mutable image")
	}
}

func TestContainerProductionGraphRejected(t *testing.T) {
	h := newContainerLab(t, "production")
	run := h.runContainers(t, containerNode(h.source, "deploy", literalInput("image", fixtureImage().Pin("linux/amd64").ID), literalInput("name", "app")))
	if run.Run.Status == "success" || h.runtime.deployments != 0 {
		t.Fatal("graph bypassed approval")
	}
}

func TestContainerStalenessAndTamper(t *testing.T) {
	h := newContainerLab(t, "test")
	old := h.capture(t)
	change := api.ContainerDecision{ContainerRef: old.ContainerRef, Action: "execute"}
	ticket, err := h.service.Review(h.actor, api.ContainerReview{Change: change, Proof: operatorProof()})
	if err != nil {
		t.Fatal(err)
	}
	h.service.Policies[0].Revision++
	if _, err = h.service.Apply(h.actor, api.ContainerApply{Change: change, Token: ticket.Token}); err == nil {
		t.Fatal("policy changed")
	}
	expired := h.capture(t)
	h.now = h.now.Add(30 * time.Minute)
	if out := h.get(t, expired.ID); len(out.Actions) != 0 {
		t.Fatal("expired preview")
	}
	v := h.apply(t, h.capture(t), h.actor, "execute")
	h.worker.Cycle(t.Context())
	plan := h.apply(t, h.restore(t, v.ID), h.actor, "execute")
	if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "UPDATE containers_packages SET ciphertext=zeroblob(length(ciphertext)) WHERE id=?", v.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	h.worker.Cycle(t.Context())
	if out := h.get(t, plan.ID); out.State != "failed" || h.runtime.restores != 0 {
		t.Fatal(out.State)
	}
}

func TestContainerUnhealthyManualReview(t *testing.T) {
	h := newContainerLab(t, "test")
	v := h.apply(t, h.capture(t), h.actor, "execute")
	h.worker.Cycle(t.Context())
	h.runtime.unhealthy = true
	pending := h.apply(t, h.restore(t, v.ID), h.actor, "execute")
	h.worker.Cycle(t.Context())
	unknown := h.get(t, pending.ID)
	if unknown.State != "review" {
		t.Fatal(unknown.State)
	}
	h.runtime.unhealthy = false
	h.apply(t, unknown, h.actor, "inspect")
	h.worker.Cycle(t.Context())
	final := h.get(t, pending.ID)
	if final.State != "success" || h.runtime.restores != 1 || h.runtime.inspections != 1 {
		t.Fatal(final.State)
	}
}

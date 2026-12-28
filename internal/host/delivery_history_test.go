//go:build delivery || containers || complete

package host

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/modules/delivery/gitstore"
)

func (b *buildLab) reuseDirectory(t *testing.T, dir, file api.Artifact) {
	t.Helper()
	p := b.profile(t, api.BuildProfile{Name: "复用目录", Products: []api.BuildProduct{{Name: "snapshot", Kind: "directory", Path: "."}}, Script: `set -eu
test -n "$MATRESTRA_WORKSPACE_ARTIFACT_ID"
test -d empty
test -x index
test "$(cat index)" = first
mkdir -p output
printf continued > output/result`})
	d := namedBuildPlan(p, api.ProductPort("snapshot"))
	d.Nodes[1].Inputs = append(d.Nodes[1].Inputs, api.GraphInput{Name: "workspace", Value: &dir.ID})
	run := b.run(t, d)
	if run.Run.Status != "success" || len(run.Steps[2].Outputs) != 1 {
		t.Fatal("history", run.Run.Status, run.Steps)
	}
	id := run.Steps[2].Outputs[0].Value
	proof, err := b.svc.Verify(b.actor, api.ArtifactRef{ProjectID: p.ProjectID, ID: id})
	if err != nil || !proof.Valid || proof.WorkspaceArtifact != dir.ID || proof.Repository != "" || proof.Entries != 4 {
		t.Fatal(proof, err)
	}
	next := b.profile(t, api.BuildProfile{Name: "继续构建", Products: []api.BuildProduct{{Name: "result", Kind: "file", Path: "output/result"}}, Script: "test -d empty && test -x index"})
	future := graphSequence(buildNode(p, "restore", api.GraphInput{Name: "workspace", Value: &dir.ID}))
	future.Nodes = append(future.Nodes, future.Nodes[2])
	future.Nodes[2] = buildNode(next, "resume", api.GraphInput{Name: "workspace", From: "restore", Port: api.ProductPort("snapshot")})
	future.Edges[1].To = "resume"
	future.Edges = append(future.Edges, api.GraphEdge{From: "resume", To: "end"})
	future.Nodes[3].Outputs = []api.GraphPort{{Name: "output", Kind: "artifact", Required: true}}
	future.Nodes[3].Inputs = []api.GraphInput{{Name: "output", From: "resume", Port: api.ProductPort("result")}}
	two := b.run(t, future)
	if two.Run.Status != "success" || len(two.Steps[3].Outputs) != 1 {
		t.Fatal("forward", two.Run.Status, two.Steps)
	}
	result, err := b.svc.Verify(b.actor, api.ArtifactRef{ProjectID: p.ProjectID, ID: two.Steps[3].Outputs[0].Value})
	if err != nil || !result.Valid || result.Digest != gitstore.Digest([]byte("continued")) || result.WorkspaceArtifact == "" {
		t.Fatal(result, err)
	}
	reject := namedBuildPlan(p, api.ProductPort("snapshot"))
	reject.Nodes[1].Inputs = append(reject.Nodes[1].Inputs, api.GraphInput{Name: "workspace", Value: &file.ID})
	if bad := b.run(t, reject); bad.Run.Status == "success" {
		t.Fatal("accepted file as workspace")
	}
	other := b.changeProject(t, api.ProjectChange{Action: "create", Name: "无关项目"})
	// A genuine, self-consistent directory in a second project must
	// not be usable by a profile in the first, even for a shared operator.
	clone := dir
	clone.ID, clone.ProjectID, clone.BuildID = rand.Text(), other.ID, rand.Text()
	clone.Location = "delivery/" + clone.ID
	tree := domain.Content{Digest: clone.Digest, Files: []domain.File{{Path: "empty", Directory: true}, {Path: "index", Data: []byte("first"), Executable: true}}}
	if !tree.Matches(clone) {
		t.Fatal("foreign test directory is invalid")
	}
	raw, _ := json.Marshal(clone)
	payload, _ := json.Marshal(tree)
	if err = b.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO delivery_artifacts(space_id,project_id,id,build_id,created_at,digest,metadata,content) VALUES(?,?,?,?,?,?,?,?)", b.space, clone.ProjectID, clone.ID, clone.BuildID, clone.CreatedAt, clone.Digest, raw, payload)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	foreign := namedBuildPlan(p, api.ProductPort("snapshot"))
	foreign.Nodes[1].Inputs = append(foreign.Nodes[1].Inputs, api.GraphInput{Name: "workspace", Value: &clone.ID})
	if bad := b.run(t, foreign); bad.Run.Status == "success" {
		t.Fatal("accepted directory from another project")
	}
}

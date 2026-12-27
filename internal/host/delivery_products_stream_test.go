//go:build delivery || containers || complete

package host

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/blob"
)

// Isolated SSH fixtures only. Inspect on the actual destination without
// ever retrieving the large file as a diagnostic response.
func TestOptInP4LargeProducts(t *testing.T) {
	b := newBuildLab(t, []string{"build", "test", "prod1"}, "delivery.artifacts", "delivery.migrate", "delivery.deploy", "delivery.targets", "delivery.request", "delivery.execute", "delivery.rollback")
	_, reviewer, _ := b.operator(t, "reviewer", "projects.read", "delivery.read", "delivery.artifacts", "delivery.approve")
	b.policy("test", "test", "")
	b.policy("prod1", "production", "/usr/local/bin/check-release")
	service := "large" + strings.ToLower(rand.Text())
	dst := b.target(t, "test", service)
	prod := b.target(t, "prod1", service)
	inventory := sampleJob("large release", "BUILD_DISTRIBUTE")
	change := api.MigrationChange{Action: "save", MigrationRef: api.MigrationRef{ProjectID: b.set.ProjectID}, Inventory: &inventory}
	draft := b.migrate(t, b.actor, change)
	if draft.Capacity != nil {
		t.Fatal("unexpected estimate")
	}
	number := func(n int64) *int64 { return &n }
	inventory.Estimate = &api.DeliveryEstimate{
		SourceFiles: number(4106), ArchiveBytes: number(27 << 20),
		Products: []api.OutputEstimate{{Bytes: number(68157441), Entries: number(1)}, {Bytes: number(2054), Entries: number(2117)}, {Bytes: number(7), Entries: number(1)}},
	}
	change.MigrationRef = draft.MigrationRef
	draft = b.migrate(t, b.actor, change)
	if draft.Capacity == nil || draft.Capacity.Blocked || draft.Capacity.ProductCount != 3 || len(draft.Blockers) != 1 || draft.Blockers[0] != "comparison" {
		t.Fatal("inventory", draft.Blockers)
	}
	lock, _ := b.largeSources(t)
	measured, err := b.svc.Capacity(b.actor, api.DeliveryCapacityQuery{ProjectID: lock.ProjectID, LockID: lock.ID, Estimate: *inventory.Estimate})
	if err != nil || measured.Blocked || *measured.Checks[0].Used != lock.Bytes || *measured.Checks[1].Used != 4106 {
		t.Fatal("measurements", err)
	}
	p := b.profile(t, api.BuildProfile{Name: "跨机大产物", Timeout: 60, Products: []api.BuildProduct{{Name: "binary", Path: "app", Kind: "file"}, {Name: "site", Path: "public", Kind: "directory"}, {Name: "manifest", Path: "manifest", Kind: "file"}}, Script: `set -eu
test "$(find src/many -type f | wc -l)" = 4100
test "$(wc -c <src/asset.bin)" = 17825801
cp src/shared/demo.txt manifest
printf 'A\n' > app
truncate -s 68157441 app
chmod +x app
python3 - <<'PY'
from pathlib import Path
root = Path("public")
(root / "empty").mkdir(parents=True)
for i in range(2050):
    (root / str(i)).write_bytes(b"s")
deep = root.joinpath(*(["directory"] * 65))
deep.mkdir(parents=True)
file = deep / "probe"
file.write_bytes(b"test")
file.chmod(0o700)
PY`})
	file, site, record := b.deployLargeBuild(t, p, lock, dst)
	if file.Repository != lock.ID || site.Repository != lock.ID {
		t.Fatal("wrong checkout")
	}
	if file.Bytes != 68157441 || !file.Executable || site.Entries != 2117 || site.Bytes != 2054 {
		t.Fatal("product metadata", file.Bytes, site.Entries, site.Bytes)
	}
	var raw, ref []byte
	if err := b.db.Read().QueryRowContext(t.Context(), "SELECT result FROM delivery_builds WHERE space_id=? AND id=?", b.space, file.BuildID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var result api.BuildResult
	if json.Unmarshal(raw, &result) != nil || result.Status != "success" || result.Progress == nil || result.Progress.Completed != 3 || result.Progress.Received <= file.Bytes+site.Bytes || result.Failure != "" {
		t.Fatal("incomplete progress", result.Progress)
	}
	if err := b.db.Read().QueryRowContext(t.Context(), "SELECT content FROM delivery_artifacts WHERE space_id=? AND id=?", b.space, file.ID).Scan(&ref); err != nil {
		t.Fatal(err)
	}
	if n, _, err := blob.Describe(ref); err != nil || n <= file.Bytes {
		t.Fatal("inline or empty body", len(ref), err)
	}
	t.Log("large product", file.Bytes, "directory entries", site.Entries, "received", result.Progress.Received, "database reference", len(ref))
	if out := b.deployment(t, record, "success"); out.After.Digest != site.Digest || out.RunID != site.RunID {
		t.Fatal("directory digest changed")
	}
	var checked bool
	if err := b.machines["test"].helper(`import json,sys,os
from pathlib import Path
root=Path("/srv/releases")/json.load(sys.stdin)/"current"
f=root.joinpath(*(["directory"]*65))/"probe"
json.dump((root/"empty").is_dir() and os.access(f,os.X_OK) and f.read_bytes()==b"test",sys.stdout)`, service, &checked); err != nil || !checked {
		t.Fatal("deep paths", err)
	}
	// The legacy observation is synthetic. The matching graph, source lock,
	// artifact and SSH target receipts are all read back from the service.
	comparison := api.JobComparison{JenkinsBuild: 1, Alias: "app", Digest: site.Digest, ArtifactID: site.ID, DeploymentID: record.ID, TestsPassed: true, BusinessPassed: true, Report: "checked directory and executable on isolated target"}
	for _, pin := range lock.Pins {
		if pin.Alias == "app" {
			comparison.Commit = pin.Commit
		}
	}
	ready := b.migrate(t, b.actor, api.MigrationChange{Action: "compare", MigrationRef: draft.MigrationRef, Comparison: &comparison})
	if ready.State != "ready" || ready.Witness == nil || ready.Witness.DeploymentID != record.ID || ready.Witness.RunID != site.RunID || len(ready.Blockers) != 0 {
		t.Fatal("migration evidence", ready.Blockers)
	}
	t.Log("verified migration", ready.State, "source files", *lock.Files, "archive", lock.Bytes, "outputs", ready.Capacity.ProductCount)
	first := b.runRelease(t, reviewer, releaseInput(file.ID, "", prod), "success")
	bad := b.products(t, b.profile(t, api.BuildProfile{Name: "失败探针", Products: p.Products[:1], Script: "printf B >app"}))[0]
	paused := b.runRelease(t, reviewer, releaseInput(bad.ID, "", prod), "paused")
	restored := b.runRelease(t, reviewer, releaseInput(file.ID, first.ID, prod), "success")
	if restored.Targets[0].Before.Slot != paused.Targets[0].ID || restored.Targets[0].After.Digest != file.Digest {
		t.Fatal("wrong rollback")
	}
	var actual string
	if err := b.machines["prod1"].helper(`import json,sys,hashlib,os
from pathlib import Path
f=Path("/srv/releases")/json.load(sys.stdin)/"current"
with f.open("rb") as r:
    digest=hashlib.file_digest(r,"sha256").hexdigest()
json.dump(str(f.stat().st_size)+":"+str(os.access(f,os.X_OK))+":"+digest,sys.stdout)`, service, &actual); err != nil || actual != fmt.Sprint(file.Bytes, ":True:", file.Digest) {
		t.Fatal("rollback on disk", actual, err)
	}
}

// Exercise the real delivery graph, including the deploy step, so the
// migration can verify the link between its build and the actual target.
func (b *buildLab) deployLargeBuild(t *testing.T, p api.BuildProfile, lock api.RepoLock, dst api.DeployTarget) (api.Artifact, api.Artifact, api.DeployRef) {
	t.Helper()
	pin := fmt.Sprintf("%s@%d", dst.ID, dst.Revision)
	d := graphSequence(buildNode(p, "make", api.GraphInput{Name: "repository", From: "entry", Port: "repository"}))
	d.Nodes[0].Parameters = []api.GraphPort{{Name: "repository", Kind: "repository", Required: true}}
	deploy := api.GraphNode{ID: "install", Type: "delivery.deploy", Version: 1, Inputs: []api.GraphInput{
		{Name: "target", Value: &pin}, {Name: "artifact", From: "make", Port: api.ProductPort("site")},
	}}
	end := d.Nodes[2]
	for _, item := range p.Products {
		end.Outputs = append(end.Outputs, api.GraphPort{Name: item.Name, Kind: "artifact", Required: true})
		end.Inputs = append(end.Inputs, api.GraphInput{Name: item.Name, From: "make", Port: api.ProductPort(item.Name)})
	}
	end.Outputs = append(end.Outputs, api.GraphPort{Name: "receipt", Kind: "text", Required: true})
	end.Inputs = append(end.Inputs, api.GraphInput{Name: "receipt", From: "install", Port: "deployment"})
	d.Nodes = append(d.Nodes[:2], deploy, end)
	d.Edges = []api.GraphEdge{{From: "entry", To: "make"}, {From: "make", To: "install"}, {From: "install", To: "end"}}
	run := b.run(t, d, api.GraphValue{Name: "repository", Value: lock.ID})
	if run.Run.Status != "success" || len(run.Steps) != 4 || len(run.Steps[3].Outputs) != 4 {
		t.Fatal("large build and deploy", run.Run.Status)
	}
	items := map[string]api.Artifact{}
	ref := api.DeployRef{ProjectID: p.ProjectID}
	for _, v := range run.Steps[3].Outputs {
		if v.Name == "receipt" {
			ref.ID = v.Value
			continue
		}
		entry, err := b.svc.Verify(b.actor, api.ArtifactRef{ProjectID: p.ProjectID, ID: v.Value})
		if err != nil || !entry.Valid || entry.Product.Name != v.Name || entry.RunID != run.Run.ID || entry.Repository != lock.ID {
			t.Fatal("unexpected product", v.Name, err)
		}
		items[v.Name] = entry.Artifact
	}
	if len(items) != 3 || ref.ID == "" || items["manifest"].Bytes != 7 {
		t.Fatal("missing output")
	}
	return items["binary"], items["site"], ref
}

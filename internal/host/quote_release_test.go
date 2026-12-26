//go:build complete

package host

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	relay "github.com/Yui100901/matrestra/internal/modules/delivery/runner"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"golang.org/x/crypto/ssh"
)

// A transient-looking check failure must not restart an external build or
// enter the packaging step. Use a separate store from the two-build proof.
func TestOptInQuoteGateStops(t *testing.T) {
	if os.Getenv("MATRESTRA_TEST_QUOTE") != "1" {
		t.Skip("requires tools/pilot-release.sh")
	}
	b := newBuildLab(t, []string{"build"})
	gate := b.profile(t, api.BuildProfile{Name: "失败门禁", Script: `printf '%s:%s\n' password hidden
exit 75`})
	pack := b.profile(t, api.BuildProfile{Name: "后续打包", Script: "echo unexpected"})
	d := graphSequence(buildNode(gate, "check"))
	d.Nodes = append(d.Nodes[:2], buildNode(pack, "pack"), d.Nodes[2])
	d.Edges[1].To = "pack"
	d.Edges = append(d.Edges, api.GraphEdge{From: "pack", To: "end"})
	run := b.run(t, d)
	if run.Run.Status != "failed" || len(run.Attempts) != 1 || run.Attempts[0].Node != "check" ||
		len(run.Steps) != 4 || run.Steps[1].Status != "failed" || run.Steps[2].Status != "skipped" {
		t.Fatal("unexpected failure path", run.Run.Status, run.Steps, run.Attempts)
	}
	b.worker.Cycle(t.Context())
	history, err := b.svc.Builds(b.actor, api.ProjectRef{ID: gate.ProjectID})
	if err != nil || len(history.Recent) != 1 {
		t.Fatal("unexpected retry", len(history.Recent), err)
	}
	record := history.Recent[0]
	if record.Exit != 75 || record.Status != "failed" || record.RunID != run.Run.ID ||
		len(record.Artifacts) != 0 || strings.TrimSpace(record.Log) != "[已脱敏]" {
		t.Fatal("unexpected check result", record.ID, record.Exit, record.Status)
	}
	t.Log("gate", run.Run.ID, "exit", record.Exit, "attempts", len(run.Attempts), "pack", run.Steps[2].Status)
}

// The isolated product is a live pricing service. Only the rate table
// changes during the release. The service is never exposed outside its host.
func TestOptInQuoteRelease(t *testing.T) {
	if os.Getenv("MATRESTRA_TEST_QUOTE") != "1" {
		t.Skip("requires tools/pilot-release.sh")
	}
	b := newBuildLab(t, []string{"build", "test", "prod1", "prod2"}, "delivery.artifacts", "delivery.deploy", "delivery.targets", "delivery.request", "delivery.execute", "delivery.rollback", "delivery.reconcile")
	_, reviewer, _ := b.operator(t, "reviewer", "projects.read", "delivery.read", "delivery.artifacts", "delivery.approve")
	_, reader, _ := b.operator(t, "limited", "projects.read", "delivery.read")
	for _, host := range []string{"test", "prod1", "prod2"} {
		stage := "production"
		if host == "test" {
			stage = "test"
		}
		b.policy(host, stage, "/usr/local/bin/check-quote")
	}
	test := b.target(t, "test", "quote")
	one, two := b.target(t, "prod1", "quote"), b.target(t, "prod2", "quote")
	p := b.profile(t, api.BuildProfile{Name: "计价表校验", Products: []api.BuildProduct{{Name: "rates", Kind: "file", Path: "rates.json"}},
		Script: "python3 -m json.tool src/demo.txt >/dev/null && cp src/demo.txt rates.json"})
	a := b.rates(t, p, `{"version":"A","price":7}`)
	ref := b.schedule(t, test, a)
	b.worker.Cycle(t.Context())
	b.deployment(t, ref, "success")
	testPID := b.quote(t, "test", "A", ref.ID, 200, 21, 0)
	if _, err := b.svc.PreviewDeploy(b.actor, deployInput(one, a)); !errors.Is(err, access.ErrDenied) {
		t.Fatal("test deploy accepted a production target", err)
	}
	first := b.runRelease(t, reviewer, releaseInput(a.ID, "", one, two), "success")
	pid1 := b.quote(t, "prod1", "A", first.Targets[0].ID, 200, 21, 0)
	pid2 := b.quote(t, "prod2", "A", first.Targets[1].ID, 200, 21, 0)

	next := b.rates(t, p, `{"version":"B","price":8}`)
	b.lostReply(t, test, next, testPID)
	paused := b.runRelease(t, reviewer, releaseInput(next.ID, "", one, two), "paused")
	bad := paused.Targets[0]
	if bad.Reason != "health_failed" || bad.Healthy || bad.Before.Digest != a.Digest || bad.After.Digest != next.Digest ||
		paused.Targets[1].Phase != "skipped" {
		t.Fatal("incorrect pause", bad.Reason, paused.Targets[1].Phase)
	}
	b.quote(t, "prod1", "B", bad.ID, 503, 0, pid1)
	b.quote(t, "prod2", "A", first.Targets[1].ID, 200, 21, pid2)
	if _, err := b.svc.PreviewRelease(b.actor, releaseInput(a.ID, "", one)); !errors.Is(err, access.ErrConflict) {
		t.Fatal("ordinary release could bypass rollback approval", err)
	}
	for _, artifact := range []string{a.ID, next.ID} {
		if _, err := b.svc.PreviewRelease(b.actor, releaseInput(artifact, paused.ID, one)); !errors.Is(err, access.ErrConflict) {
			t.Fatal("paused release accepted as a recovery source", err)
		}
	}
	restored := b.runRelease(t, reviewer, releaseInput(a.ID, first.ID, one), "success")
	d := restored.Targets[0]
	if d.Before.Slot != bad.ID || d.Before.Digest != next.Digest || d.After.Digest != a.Digest || d.Artifact.ID != a.ID ||
		d.Artifact.BuildID != a.BuildID || d.Artifact.RunID != a.RunID || !d.Healthy || restored.RestoreID != first.ID {
		t.Fatal("did not use the original verified file")
	}
	b.quote(t, "prod1", "A", d.ID, 200, 21, pid1)
	b.quote(t, "prod2", "A", first.Targets[1].ID, 200, 21, pid2)
	builds, err := b.svc.Builds(b.actor, api.ProjectRef{ID: p.ProjectID})
	// The fixture's clock may give both builds the same start time.
	if err != nil || len(builds.Recent) != 2 || a.BuildID == next.BuildID {
		t.Fatal("unexpected build count", len(builds.Recent), err)
	}
	expected := map[string]string{a.BuildID: a.ID, next.BuildID: next.ID}
	for _, record := range builds.Recent {
		if artifact, ok := expected[record.ID]; !ok || len(record.Artifacts) != 1 || artifact != record.Artifacts[0] {
			t.Fatal("unexpected build or replacement artifact", record.ID, record.Artifacts)
		}
		delete(expected, record.ID)
	}
	releases := []api.ReleaseDetail{first, paused, restored}
	b.checkReleaseHistory(t, reader, releases)
	b.quoteConsole(t, releases)
}

func (b *buildLab) rates(t *testing.T, profile api.BuildProfile, source string) api.Artifact {
	t.Helper()
	sha := commitSource(t, b.dir, source)
	// One short path in a tar: header, payload rounded to a block, two end
	// blocks. The build copies the checked payload without transformation.
	files, size, entries := int64(1), int64(len(source)), int64(1)
	archive := 512 + (size+511)/512*512 + 1024
	q := api.DeliveryCapacityQuery{ProjectID: profile.ProjectID, Estimate: api.DeliveryEstimate{
		ArchiveBytes: &archive, SourceFiles: &files, Products: []api.OutputEstimate{{Bytes: &size, Entries: &entries}},
	}}
	report, err := b.svc.Capacity(b.actor, q)
	if err != nil || report.Blocked || len(report.Checks) != 4 {
		t.Fatal("capacity", report, err)
	}
	expected := map[string]int64{"source_bytes": archive, "source_files": files, "product_bytes": size, "product_entries": entries}
	for _, c := range report.Checks {
		if n, ok := expected[c.Code]; !ok || c.Used == nil || *c.Used != n || c.AtLeast || c.Blocked || *c.Used > c.Limit {
			t.Fatal("missing or invalid measurement", c.Code)
		}
		delete(expected, c.Code)
		t.Log("preflight", c.Code, *c.Used, "/", c.Limit)
	}
	lock, err := b.svc.Lock(b.actor, api.RepoRef{ProjectID: b.set.ProjectID, Revision: b.set.Revision})
	if err != nil || lock.Files == nil || int64(*lock.Files) != files || lock.Bytes != archive || len(lock.Pins) != 1 || lock.Pins[0].Commit != sha {
		t.Fatal("source and estimate disagree", lock.ID, err)
	}
	v := b.productsFromLock(t, profile, lock)[0]
	if v.Repository != lock.ID || v.Bytes != size || v.Entries != int(entries) || len(v.Pins) != 1 || v.Pins[0].Commit != sha {
		t.Fatal("artifact and estimate disagree", v.Bytes, v.Entries, v.Repository, lock.ID)
	}
	t.Log("commit", sha, "lock", lock.ID, "build", v.BuildID, "run", v.RunID, "artifact", v.ID, "digest", v.Digest)
	return v
}

func (b *buildLab) lostReply(t *testing.T, target api.DeployTarget, file api.Artifact, pid int) {
	t.Helper()
	original := b.svc.Transfer
	defer func() { b.svc.Transfer = original }()
	switched := 0
	b.svc.Transfer = func(c *ssh.Client, r relay.Transfer) (relay.Receipt, error) {
		out, err := relay.Deploy(c, r)
		if r.Action == "activate" && err == nil {
			switched++
			return relay.Receipt{}, errors.New("simulate reply loss after activation")
		}
		return out, err
	}
	ref := b.schedule(t, target, file)
	b.worker.Cycle(t.Context())
	b.deployment(t, ref, "review")
	b.quote(t, "test", "B", ref.ID, 200, 24, pid)
	if _, err := b.svc.PreviewDeploy(b.actor, deployInput(target, file)); !errors.Is(err, access.ErrConflict) {
		t.Fatal("unconfirmed host not locked", err)
	}
	if d := b.reconcile(t, ref); d.Status != "success" || d.After.Digest != file.Digest || switched != 1 {
		t.Fatal("unsafe reconciliation", d.Status, switched)
	}
	t.Log("lost acknowledgement", ref.ID, "review to success, activations", switched)
}

func (b *buildLab) quote(t *testing.T, host, version, slot string, status, total, priorPID int) int {
	t.Helper()
	var reply struct {
		PID, Health, Status, Total int
		Version, Disk, Slot        string
	}
	if err := b.machines[host].helper(`import http.client, json, sys
from pathlib import Path
json.load(sys.stdin)
current = Path("/srv/releases/quote/current")
disk = json.loads(current.read_text())["version"]
link = str(current.readlink())
def get(path):
    c = http.client.HTTPConnection("127.0.0.1", 8181, timeout=3)
    c.request("GET", path)
    r = c.getresponse()
    data = json.load(r)
    c.close()
    return r.status, data
health, live = get("/health")
status, result = get("/quote?units=3")
if live["pid"] != result["pid"] or live["version"] != result["version"]:
    raise ValueError("process changed")
json.dump(dict(result, health=health, status=status, disk=disk, slot=link), sys.stdout)`, struct{}{}, &reply); err != nil {
		t.Fatal("probe", host, err)
	}
	if reply.Disk != version || reply.Slot != "versions/"+slot+"/payload" {
		t.Fatal("unexpected file or slot", host, reply.Disk, reply.Slot)
	}
	if reply.PID <= 0 || priorPID != 0 && reply.PID != priorPID || reply.Health != status || reply.Status != status ||
		reply.Version != version || reply.Total != total {
		t.Fatal("live response", host, reply)
	}
	t.Log("observed", host, version, "slot", slot, "pid", reply.PID, "health", reply.Health, "quote", reply.Status, "total", reply.Total)
	return reply.PID
}

func (b *buildLab) checkReleaseHistory(t *testing.T, reader context.Context, releases []api.ReleaseDetail) {
	t.Helper()
	for _, r := range releases {
		for _, original := range r.Targets {
			ref := api.DeployRef{ProjectID: b.set.ProjectID, ID: original.ID}
			got := b.deployment(t, ref, original.Status)
			if got.ReleaseID != r.ID || got.Before != original.Before || got.After != original.After ||
				got.Target.Fingerprint != original.Target.Fingerprint || got.Target.PolicyRevision != original.Target.PolicyRevision ||
				got.Artifact.BuildID != original.Artifact.BuildID || got.Phase != original.Phase || got.Reason != original.Reason {
				t.Fatal("history changed", original.ID)
			}
			if denied, err := b.svc.InspectDeployment(reader, ref); !errors.Is(err, access.ErrDenied) || denied.ID != "" {
				t.Fatal("restricted reader", err)
			}
		}
	}
}

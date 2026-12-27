//go:build delivery || containers || complete

package host

import (
	"crypto/rand"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
)

// Only the isolated streams fixture mounts this tiny filesystem. Never
// exhaust the build directory, a host volume or the regular release root.
func TestOptInP4TargetFull(t *testing.T) {
	b := newBuildLab(t, []string{"build", "test"}, "delivery.artifacts", "delivery.deploy", "delivery.targets")
	b.policy("test", "test", "")
	const root = "/srv/limited"
	b.svc.Hosts[len(b.svc.Hosts)-1].Root = root
	var capacity int64
	if err := b.machines["test"].helper(`import json,os,sys
p=json.load(sys.stdin)
v=os.statvfs(p)
json.dump(v.f_frsize*v.f_blocks if os.path.ismount(p) and os.geteuid()!=0 else 0,sys.stdout)`, root, &capacity); err != nil || capacity != 2<<20 {
		t.Fatal("expected a separate 2 MiB test mount", capacity, err)
	}

	service := "quota" + strings.ToLower(rand.Text())
	dst := b.target(t, "test", service)
	p := b.profile(t, api.BuildProfile{Name: "目标空间恢复", Products: []api.BuildProduct{
		{Name: "initial", Path: "one", Kind: "file"},
		{Name: "large", Path: "two", Kind: "file"},
		{Name: "next", Path: "three", Kind: "file"},
	}, Script: "set -eu\nprintf A >one\ntruncate -s 3145728 two\nprintf C >three"})
	files := map[string]api.Artifact{}
	for _, f := range b.products(t, p) {
		files[f.Product.Name] = f
	}
	if files["initial"].Bytes != 1 || files["next"].Bytes != 1 || files["large"].Bytes != 3<<20 {
		t.Fatal("fixture size")
	}
	deploy := func(file api.Artifact, want string) api.Deployment {
		t.Helper()
		ref := b.schedule(t, dst, file)
		b.worker.Cycle(t.Context())
		return b.deployment(t, ref, want)
	}
	first := deploy(files["initial"], "success")
	failed := deploy(files["large"], "failed")
	if failed.Phase != "aborted" || failed.Reason != "target_full" || failed.Before != first.After || failed.After != first.After {
		t.Fatal("wrong deployment failure or changed baseline", failed.Phase, failed.Reason)
	}
	// Check the real link and the failed slot on the SSH host. Only its
	// terminal marker may remain, so activation cannot reuse partial bytes.
	var clean bool
	if err := b.machines["test"].helper(`import json,sys
from pathlib import Path
root,service,slot=json.load(sys.stdin)
base=Path(root)/service
failed=base/"versions"/slot
json.dump((base/"current").read_bytes()==b"A" and [p.name for p in failed.iterdir()]==["aborted"],sys.stdout)`,
		[]string{root, service, failed.ID}, &clean); err != nil || !clean {
		t.Fatal("failed transfer changed current or left staging bytes", err)
	}
	next := deploy(files["next"], "success")
	if next.Before != first.After || next.After.Digest != files["next"].Digest {
		t.Fatal("fresh request did not advance from the original version")
	}
	var active string
	if err := b.machines["test"].helper(`import json,sys
from pathlib import Path
root,service=json.load(sys.stdin)
json.dump((Path(root)/service/"current").read_text(),sys.stdout)`, []string{root, service}, &active); err != nil || active != "C" {
		t.Fatal("new deployment not active", err)
	}
	t.Log("2 MiB disposable target, 3 MiB transfer: target_full, active version retained, staging removed, new request successful")
}

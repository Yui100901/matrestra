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
	capacity, err := b.machines["test"].readFixture(`IFS= read -r root
test "$(id -u)" != 0
awk -v path="$root" '$5 == path {mounted=1} END {exit !mounted}' /proc/self/mountinfo
set -- $(stat -f -c '%S %b' "$root")
printf '%s' "$(($1 * $2))"`, root)
	if err != nil || capacity != "2097152" {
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
	if _, err := b.machines["test"].readFixture(`IFS= read -r root
IFS= read -r service
IFS= read -r slot
base="$root/$service"
test "$(wc -c < "$base/current")" = 1
test "$(cat "$base/current")" = A
test "$(ls -A "$base/versions/$slot")" = aborted`, root, service, failed.ID); err != nil {
		t.Fatal("failed transfer changed current or left staging bytes", err)
	}
	next := deploy(files["next"], "success")
	if next.Before != first.After || next.After.Digest != files["next"].Digest {
		t.Fatal("fresh request did not advance from the original version")
	}
	active, err := b.machines["test"].readFixture(`IFS= read -r root
IFS= read -r service
cat "$root/$service/current"`, root, service)
	if err != nil || active != "C" {
		t.Fatal("new deployment not active", err)
	}
	t.Log("2 MiB disposable target, 3 MiB transfer: target_full, active version retained, staging removed, new request successful")
}

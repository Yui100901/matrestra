package acceptance

import (
	"errors"
	"testing"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	"github.com/Yui100901/matrestra/internal/modules/containers/engine"
)

// A named volume shared by two containers survives removal. A new
// --volumes-from reference, in contrast, must invalidate either action.
func TestStandaloneOnEngine(t *testing.T) {
	c := connect(t)
	ctx := t.Context()
	app := executable(t, "service")
	image := build(t, c, app, domain.Sum(app))
	volume := name()
	docker(t, "volume", "create", volume)
	t.Cleanup(func() { docker(t, "volume", "rm", volume) })
	create := func(label string, args ...string) string {
		t.Helper()
		spec := []string{"create", "--name", label, "--network=none", "--read-only", "--cap-drop=ALL",
			"--security-opt=no-new-privileges", "--env", "FIXTURE=42"}
		spec = append(spec, args...)
		return docker(t, append(spec, image)...)
	}
	original, next := "source-"+name(), "renamed-"+name()
	mount := "type=volume,source=" + volume + ",target=/data,volume-nocopy"
	id := create(original, "--mount", mount)
	removed := false
	t.Cleanup(func() {
		if !removed {
			docker(t, "rm", "-f", id)
		}
	})
	docker(t, "start", id)
	waitHealth(t, id)
	if _, err := c.PlanStandalone(ctx, id, "remove_container", ""); !errors.Is(err, engine.ErrUnsafe) {
		t.Fatal("running container eligible for removal", err)
	}
	docker(t, "stop", "-t", "5", id)
	peer := create("reader-"+name(), "--mount", mount+",readonly")
	t.Cleanup(func() { docker(t, "rm", "-f", peer) })
	managed := create("owned-"+name(), "--label", "matrestra.project=fixture")
	t.Cleanup(func() { docker(t, "rm", "-f", managed) })
	if _, err := c.PlanStandalone(ctx, managed, "rename", next); !errors.Is(err, engine.ErrUnsafe) {
		t.Fatal("managed container eligible for rename", err)
	}
	block := func(plan engine.Process, action, target string) {
		t.Helper()
		ref := create("dependent-"+name(), "--volumes-from", id+":ro")
		defer docker(t, "rm", "-f", ref)
		if _, err := c.Standalone(ctx, plan, action, target, false); !errors.Is(err, engine.ErrProcessChanged) {
			t.Fatal("new dependency did not invalidate", action, err)
		}
		if docker(t, "inspect", "--format", "{{.Name}} {{.State.Status}}", id) != "/"+plan.Name+" exited" {
			t.Fatal("container changed despite a new reference", action)
		}
	}
	rename, err := c.PlanStandalone(ctx, id, "rename", next)
	if err != nil || rename.Name != original {
		t.Fatal("rename preview", err)
	}
	block(rename, "rename", next)
	for _, lookup := range []bool{false, true} {
		if status, err := c.Standalone(ctx, rename, "rename", next, lookup); err != nil || status != "exited" {
			t.Fatal("rename or read-only recovery", lookup, status, err)
		}
	}
	remove, err := c.PlanStandalone(ctx, id, "remove_container", "")
	if err != nil || remove.Name != next {
		t.Fatal("removal preview", err)
	}
	block(remove, "remove_container", "")
	for _, lookup := range []bool{false, true} {
		if status, err := c.Standalone(ctx, remove, "remove_container", "", lookup); err != nil || status != "removed" {
			t.Fatal("remove or read-only recovery", lookup, status, err)
		}
		removed = true
	}
	if marker(t, peer) != "fixture-v1" {
		t.Fatal("removing the container changed data in the shared volume")
	}
}

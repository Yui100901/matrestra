package acceptance

import (
	"crypto/rand"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	"github.com/Yui100901/matrestra/internal/modules/containers/engine"
)

// The graph deployment profile has no volume, environment override or
// writable root. Check both the immediate result and a new SSH connection.
func TestDeploy(t *testing.T) {
	c := connect(t)
	ctx := t.Context()
	// A Linux binary can include trailing data. Ensure the old artifact
	// budget does not prevent a real build and health check over SSH.
	app := append(executable(t, "probe"), make([]byte, 17<<20)...)
	id := build(t, c, app, domain.Sum(app))
	dst := engine.Target{Operation: rand.Text(), Name: name(), Digest: id}
	t.Cleanup(func() {
		for _, container := range strings.Fields(docker(t, "ps", "-aq", "--no-trunc", "--filter", "name=^/"+dst.Name+"$")) {
			docker(t, "rm", "-f", container)
		}
	})
	v, err := c.Deploy(ctx, dst, false)
	if err != nil || v.Image != id || v.Health != "healthy" || !domain.ContainerID.MatchString(v.Container) || len(v.Mounts) != 0 {
		t.Fatal("isolated deployment", err)
	}
	if _, err = c.Deploy(ctx, dst, false); err == nil {
		t.Fatal("replaced an existing container")
	}
	again, err := connect(t).Deploy(ctx, dst, true)
	if err != nil || again.Container != v.Container || again.Health != v.Health || again.Configuration != v.Configuration {
		t.Fatal("deployment verification", err)
	}
	dst.Operation = rand.Text()
	if _, err := c.Deploy(ctx, dst, true); err == nil {
		t.Fatal("accepted an unrelated receipt")
	}
}

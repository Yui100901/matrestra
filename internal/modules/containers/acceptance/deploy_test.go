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
	app := append(executable(t, "probe"), make([]byte, 65<<20)...)
	if _, err := rand.Read(app[len(app)-(65<<20):]); err != nil {
		t.Fatal(err)
	}
	id := build(t, c, app, domain.Sum(app))
	img, err := c.Export(ctx, id)
	if err != nil {
		t.Fatal("large export", err)
	}
	defer img.Close()
	pin := img.Pin(c.Identity().Platform)
	m, err := domain.ParseManifest(img.Manifest, pin.Manifest)
	if err != nil || len(m.Layers) != 1 || m.Layers[0].Size <= domain.MaxImage {
		t.Fatal("small or unverifiable layer", err)
	}
	// Only the fixture just built from a fresh random payload is removed.
	docker(t, "image", "rm", id)
	if _, err = c.LocalID(ctx, pin); err != engine.ErrMissing {
		t.Fatal("image still present", err)
	}
	if err = c.Import(ctx, img, pin); err != nil {
		t.Fatal("large import", err)
	}
	installed, err := c.LocalID(ctx, pin)
	if err != nil || installed != id {
		t.Fatal("imported identity", err)
	}
	t.Log("reimported large layer", m.Layers[0].Size, "manifest", pin.Manifest)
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

package acceptance

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	"github.com/Yui100901/matrestra/internal/modules/containers/engine"
)

func executable(t *testing.T, fixture string) []byte {
	path := t.TempDir() + "/app"
	cmd := exec.CommandContext(t.Context(), "go", "build", "-trimpath", "-ldflags=-s -w", "-o", path, "./testdata/"+fixture)
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fixture: %s", out)
	}
	return file(t, path)
}

func waitHealth(t *testing.T, id string) {
	t.Helper()
	for range 60 {
		if docker(t, "inspect", "--format", "{{.State.Health.Status}}", id) == "healthy" {
			return
		}
		time.Sleep(250 * time.Millisecond)
	}
	t.Fatal("fixture unhealthy")
}

func source(t *testing.T, c *engine.Client) domain.Bundle {
	t.Helper()
	ctx := t.Context()
	app := executable(t, "service")
	id := build(t, c, app, domain.Sum(app))
	volume := name()
	docker(t, "volume", "create", volume)
	t.Cleanup(func() { docker(t, "volume", "rm", volume) })
	create := func(command ...string) string {
		args := []string{"create", "--name", name(), "--network=none", "--read-only", "--cap-drop=ALL", "--security-opt=no-new-privileges", "--cgroupns=private", "--ipc=private",
			"--env", "FIXTURE=42", "--workdir", "/", "--mount", "type=volume,source=" + volume + ",target=/data,volume-nocopy", id}
		object := docker(t, append(args, command...)...)
		t.Cleanup(func() { docker(t, "rm", "-f", "-v", object) })
		return object
	}
	src := create()
	docker(t, "start", src)
	waitHealth(t, src)
	preview, err := c.Preview(ctx, src)
	if err != nil || !preview.Running || len(preview.Mounts) != 1 || preview.Mounts[0].Name != volume {
		t.Log("synthetic source profile", docker(t, "inspect", "--format", "{{with .HostConfig}}{{.NetworkMode}} {{.IpcMode}} {{.CgroupnsMode}} {{.UsernsMode}} {{.SecurityOpt}} {{.CapDrop}} {{.PidsLimit}} {{.RestartPolicy.Name}} {{len .Mounts}}{{end}}", src))
		t.Fatal("running preview", err)
	}
	peer := create("wait")
	docker(t, "start", peer)
	if _, err = c.Capture(ctx, preview); err == nil {
		t.Fatal("new writer was ignored")
	}
	if docker(t, "inspect", "--format", "{{.State.Status}}", src) != "running" {
		t.Fatal("stopped despite new writer")
	}
	waitHealth(t, peer)
	docker(t, "stop", "-t", "5", peer)
	bundle, err := c.Capture(ctx, preview)
	if err != nil {
		t.Fatal("capture after writer exit", err)
	}
	items, err := c.Inventory(ctx)
	if err != nil {
		t.Fatal("inventory", err)
	}
	for _, target := range []string{src, peer} {
		found := false
		for _, item := range items.Containers {
			if item.ID == target {
				found = item.State == "exited" && len(item.Mounts) == 1 && item.Mounts[0].Access == "rw"
			}
		}
		if !found {
			t.Fatal("stale inventory")
		}
	}
	if (bundle.Pin.ID != id && bundle.Pin.Manifest != id) || len(bundle.Volumes) != 1 || len(bundle.Volumes[0].Tree) != 4 ||
		!bytes.Equal(bundle.Volumes[0].Tree[3].Data, []byte("fixture-v1")) || bundle.Volumes[0].Tree[3].Mode != 0640 {
		t.Fatal("incorrect data or permissions")
	}
	if _, err = c.Capture(ctx, preview); err == nil {
		t.Fatal("stale stop confirmation")
	}
	return bundle
}

func TestCapture(t *testing.T) {
	c := connect(t)
	bundle := source(t, c)
	data, err := bundle.Encode()
	if err != nil {
		t.Fatal(err)
	}
	digest := domain.Sum(data)
	if _, err = domain.Decode(data, digest); err != nil {
		t.Fatal(err)
	}
	if dir := os.Getenv("MATRESTRA_TEST_EXPORT"); dir != "" {
		write(t, dir+"/fixture.json", data)
		write(t, dir+"/digest", []byte(digest))
	}
	data[len(data)-5] ^= 1
	if _, err = domain.Decode(data, digest); err == nil {
		t.Fatal("accepted corrupt package")
	}
	if strings.Contains(string(data), "http_proxy=") {
		t.Fatal("inherited client environment")
	}
	t.Log("stopped inventory, peer rejection, volume and damage checks passed")
}

package acceptance

import (
	"context"
	"io"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/internal/modules/containers/engine"
)

func connect(t *testing.T) *engine.Client {
	t.Helper()
	requireLab(t)
	sshClient := sshSocket(t)
	host := engine.Identity{ID: docker(t, "info", "--format", "{{.ID}}"), Platform: "linux/" + runtime.GOARCH}
	client, err := engine.Open(t.Context(), socket, sshClient.DialContext, host, func(context.Context) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.Close)
	t.Log("Docker", docker(t, "version", "--format", "{{.Server.Version}}"), host.Platform, "via restricted SSH")
	return client
}

func build(t *testing.T, c *engine.Client, data []byte, sha string) string {
	t.Helper()
	before := strings.Fields(docker(t, "image", "ls", "--all", "--no-trunc", "--quiet"))
	source := engine.Executable{Size: int64(len(data)), Write: func(_ context.Context, w io.Writer) error { _, err := w.Write(data); return err }}
	id, err := c.Build(t.Context(), source, sha, c.Identity().Platform)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(before, id) {
		t.Cleanup(func() {
			images := strings.Fields(docker(t, "image", "ls", "--all", "--no-trunc", "--quiet"))
			if slices.Contains(images, id) {
				docker(t, "image", "rm", id)
			}
		})
	}
	return id
}

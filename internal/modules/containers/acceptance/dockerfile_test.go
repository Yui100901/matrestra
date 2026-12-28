package acceptance

import (
	"context"
	"crypto/rand"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
)

// Only the explicitly isolated Linux job may opt in. The restricted SSH
// fixture provides the sole engine transport; no base image pull is needed.
func TestContainerDockerfileIsolated(t *testing.T) {
	c := connect(t)
	payload := rand.Text()
	walk := func(_ context.Context, visit func(string, int64, bool, bool, io.Reader) error) error {
		if err := visit("app", 0, true, false, strings.NewReader("")); err != nil {
			return err
		}
		for _, f := range [][2]string{{"app/Containerfile", "FROM scratch\nARG RELEASE\nLABEL release=$RELEASE\nCOPY payload /payload\n"}, {"app/payload", payload}} {
			if err := visit(f[0], int64(len(f[1])), false, false, strings.NewReader(f[1])); err != nil {
				return err
			}
		}
		return nil
	}
	input, err := domain.PrepareBuild(t.Context(), walk, "app", "Containerfile")
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	input.Arguments = map[string]string{"RELEASE": "test + 2"}
	before := strings.Fields(docker(t, "image", "ls", "--all", "--no-trunc", "--quiet"))
	id, err := c.BuildDockerfile(t.Context(), input, c.Identity().Platform, func(line string) error {
		if strings.Contains(line, payload) {
			t.Fatal("unredacted progress")
		}
		return nil
	})
	if err != nil || !domain.Digest(id) {
		t.Fatal("missing verified image", err)
	}
	if !slices.Contains(before, id) {
		t.Cleanup(func() { docker(t, "image", "rm", id) })
	}
	if docker(t, "image", "inspect", "--format", "{{.Config.Labels.release}}", id) != input.Arguments["RELEASE"] {
		t.Fatal("builder did not receive the selected argument")
	}
	if _, err := c.InspectImage(t.Context(), id); err != nil {
		t.Fatal(err)
	}
}

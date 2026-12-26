//go:build complete

package host

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	deliveryhttp "github.com/Yui100901/matrestra/internal/modules/delivery/http"
	iamhttp "github.com/Yui100901/matrestra/internal/modules/iam/http"
	projectshttp "github.com/Yui100901/matrestra/internal/modules/projects/http"
)

// Inspect the original releases through the same store after rolling back.
func (b *buildLab) quoteConsole(t *testing.T, releases []api.ReleaseDetail) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 120*time.Second)
	defer cancel()
	r := router(func() bool { return true })
	mountIdentity(ctx, r, b.s, b.Manager, nil)
	protected := r.With(iamhttp.Protect(b.s))
	projectshttp.Mount(protected, b.service)
	deliveryhttp.Mount(protected, b.svc)
	dir := filepath.Join("..", "..", "web")
	root, err := mountConsole(r, filepath.Join(dir, "dist-complete"))
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	srv := httptest.NewServer(r)
	defer srv.Close()
	input, err := json.Marshal(map[string]any{"url": srv.URL, "password": operatorProof().Password, "releases": releases, "project": b.set.ProjectID})
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, "node", "tests/pilot-release.mjs")
	cmd.Dir, cmd.Stdin = dir, bytes.NewReader(input)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("quote console %v\n%s", err, output)
	}
	t.Log(string(output))
}

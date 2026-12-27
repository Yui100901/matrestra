package host

import (
	"context"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	containershttp "github.com/Yui100901/matrestra/internal/modules/containers/http"
	deliveryhttp "github.com/Yui100901/matrestra/internal/modules/delivery/http"
	iamhttp "github.com/Yui100901/matrestra/internal/modules/iam/http"
	projectshttp "github.com/Yui100901/matrestra/internal/modules/projects/http"
)

// Use production and test policies, real sessions, project scopes, approval
// tickets, SQLite, package sealing and worker. The remote engine is a fixture.
func TestContainerConsole(t *testing.T) {
	tag := os.Getenv("MATRESTRA_TEST_CONTAINER_WEB")
	if tag == "" {
		t.Skip("requires a built console, Node and Chrome")
	}
	if tag != "containers" && tag != "complete" {
		t.Fatal("unknown assembly")
	}
	for _, stage := range []string{"production", "test"} {
		t.Run(stage, func(t *testing.T) {
			containerConsole(t, tag, stage)
		})
	}
}

func containerConsole(t *testing.T, tag, stage string) {
	ctx, cancel := context.WithTimeout(t.Context(), 150*time.Second)
	defer cancel()
	h := newContainerLab(t, stage)
	var restart *restartFixture
	if stage == "test" {
		restart, _ = enableRestartFixture(t, h)
	}
	r := router(func() bool { return true })
	mountIdentity(ctx, r, h.s, h.Manager, nil)
	api := r.With(iamhttp.Protect(h.s))
	projectshttp.Mount(api, h.projectLab.service)
	containershttp.Mount(api, h.service)
	deliveryhttp.Mount(api, h.svc)
	dir := filepath.Join("..", "..", "web")
	root, err := mountConsole(r, filepath.Join(dir, "dist-"+tag))
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	srv := httptest.NewServer(r)
	defer srv.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(250 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				h.worker.Cycle(ctx)
			}
		}
	}()
	cmd := exec.CommandContext(ctx, "node", "tests/containers.mjs")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "TEST_CONTAINER_URL="+srv.URL, "TEST_CONTAINER_LOGIN="+operatorProof().Password, "TEST_CONTAINER_STAGE="+stage)
	data, err := cmd.CombinedOutput()
	cancel()
	<-done
	if err != nil {
		t.Fatalf("console %s: %v\n%s", tag, err, data)
	}
	if restart != nil && restart.writes != 1 {
		t.Fatal("expected one confirmed restart")
	}
	if h.runtime.captures != 1 || h.runtime.restores != 1 {
		t.Fatal("expected one capture and one restore")
	}
}

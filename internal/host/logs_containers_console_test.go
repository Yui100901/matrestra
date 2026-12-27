//go:build complete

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
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	iamhttp "github.com/Yui100901/matrestra/internal/modules/iam/http"
	"github.com/Yui100901/matrestra/internal/modules/logs"
	stream "github.com/Yui100901/matrestra/internal/modules/logs/app"
	logshttp "github.com/Yui100901/matrestra/internal/modules/logs/http"
	projectshttp "github.com/Yui100901/matrestra/internal/modules/projects/http"
	"github.com/Yui100901/matrestra/internal/modules/services"
)

// Exercise the real project, target, inventory, confirmation and subscription
// APIs. Only the SSH endpoint and the Docker daemon are substituted.
func TestContainerLogConsole(t *testing.T) {
	if os.Getenv("MATRESTRA_TEST_CONTAINER_WEB") != "complete" {
		t.Skip("requires the complete console and Chrome")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	h := newStagedContainerLab(t, "production", "test", services.Bundle, logs.Bundle)
	h.bind(t, h.user, h.create(t, "collector", "logs.read", "logs.collect", "logs.manage", "logs.create"), domain.Whole)
	docker := new(containerLogFixture)
	h.runtime.Engine = docker
	ports := &featurePorts{logs: &stream.Service{Runtime: h.roleLab.runtime(), Providers: map[string]stream.Adapter{}}}
	ports.shareContainerLogs(h.service)
	ports.deploymentLogs(ports.logs)
	r := router(func() bool { return true })
	mountIdentity(ctx, r, h.s, h.Manager, nil)
	api := r.With(iamhttp.Protect(h.s))
	projectshttp.Mount(api, h.projectLab.service)
	deliveryhttp.Mount(api, h.svc)
	containershttp.Mount(api, h.service)
	logshttp.Mount(api, ports.logs)
	dir := filepath.Join("..", "..", "web")
	root, err := mountConsole(r, filepath.Join(dir, "dist-complete"))
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	srv := httptest.NewServer(r)
	defer srv.Close()
	cmd := exec.CommandContext(ctx, "node", "tests/container-logs.mjs")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "TEST_CONTAINER_URL="+srv.URL, "TEST_CONTAINER_LOGIN="+operatorProof().Password)
	if data, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("console: %v\n%s", err, data)
	}
}

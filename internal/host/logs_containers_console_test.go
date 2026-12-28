//go:build complete

package host

import (
	"context"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/internal/modules/containers/engine"
	containershttp "github.com/Yui100901/matrestra/internal/modules/containers/http"
	deliveryhttp "github.com/Yui100901/matrestra/internal/modules/delivery/http"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	iamhttp "github.com/Yui100901/matrestra/internal/modules/iam/http"
	"github.com/Yui100901/matrestra/internal/modules/logs"
	stream "github.com/Yui100901/matrestra/internal/modules/logs/app"
	logshttp "github.com/Yui100901/matrestra/internal/modules/logs/http"
	projectshttp "github.com/Yui100901/matrestra/internal/modules/projects/http"
	"github.com/Yui100901/matrestra/internal/modules/services"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type serviceLogFixture struct{ containerLogFixture }

func (f *serviceLogFixture) Logs(ctx context.Context, selector string, pos engine.LogPosition) (engine.LogPage, error) {
	if selector != "name:app" {
		return engine.LogPage{}, access.ErrInvalid
	}
	id := strings.Repeat("c", 64)
	page, err := f.containerLogFixture.Logs(ctx, id, pos)
	page.Next.Epoch = id
	return page, err
}

// Exercise the real project, target, inventory, confirmation and subscription
// APIs. Only the SSH endpoint and the Docker daemon are substituted.
func TestContainerLogConsole(t *testing.T) {
	if os.Getenv("MATRESTRA_TEST_CONTAINER_WEB") != "complete" {
		t.Skip("requires the complete console and Chrome")
	}
	runProjectLogConsole(t, "container-logs", false)
}

func TestServiceRuntimeConsole(t *testing.T) {
	if os.Getenv("MATRESTRA_TEST_SERVICE_RUNTIME") != "complete" {
		t.Skip("requires the complete console and Chrome")
	}
	runProjectLogConsole(t, "service-runtime", true)
}

func runProjectLogConsole(t *testing.T, script string, controls bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	h := newStagedContainerLab(t, "production", "test", services.Bundle, logs.Bundle)
	h.bind(t, h.user, h.create(t, "collector", "logs.read", "logs.filter", "logs.collect", "logs.manage", "logs.create"), domain.Whole)
	docker := new(containerLogFixture)
	h.runtime.Engine = docker
	var restart *restartFixture
	if controls {
		h.runtime.Engine = new(serviceLogFixture)
		restart, _ = enableRestartFixture(t, h)
	}
	ports := &featurePorts{logs: &stream.Service{Runtime: h.roleLab.runtime(), Providers: map[string]stream.Adapter{}}}
	if err := ports.logs.EnableHistory(h.keyFor(t, stream.HistoryKeyPurpose)); err != nil {
		t.Fatal(err)
	}
	ports.shareContainerLogs(h.service)
	ports.deploymentLogs(ports.logs)
	if controls {
		done := make(chan struct{})
		go func() { defer close(done); ports.logs.RunFollowers(ctx) }()
		defer func() { cancel(); <-done }()
	}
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
	cmd := exec.CommandContext(ctx, "node", "tests/"+script+".mjs")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "TEST_CONTAINER_URL="+srv.URL, "TEST_CONTAINER_LOGIN="+operatorProof().Password,
		"TEST_SERVICE_PROJECT="+h.source.ProjectID, "TEST_SERVICE_TARGET="+h.source.TargetID)
	if data, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("console: %v\n%s", err, data)
	}
	if controls {
		h.worker.Cycle(ctx)
		if restart.writes != 1 {
			t.Fatal("expected one reviewed production restart", restart.writes)
		}
	}
}

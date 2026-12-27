package host

import (
	"context"
	"crypto/rand"
	"database/sql"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	control "github.com/Yui100901/matrestra/internal/modules/containers/app"
	containershttp "github.com/Yui100901/matrestra/internal/modules/containers/http"
	deliveryhttp "github.com/Yui100901/matrestra/internal/modules/delivery/http"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	iamhttp "github.com/Yui100901/matrestra/internal/modules/iam/http"
	projectshttp "github.com/Yui100901/matrestra/internal/modules/projects/http"
	remote "github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"golang.org/x/crypto/ssh"
)

// Use production and test policies, real sessions, project scopes, confirmation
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
	// The SSH channel and daemon are fixtures. Docker enrollment, grants,
	// preview, encrypted options, worker, receipts and HTTP routes are real.
	id := rand.Text()
	h.bind(t, h.user, h.create(t, "bind server", "containers.read", "containers.bind"), domain.Whole)
	h.service.Freeze = func(ctx context.Context, tx *sql.Tx, a access.Subject, node string) (remote.Target, error) {
		v, err := h.svc.Freeze(ctx, tx, a, node)
		if node == id {
			v.Binding.Trusted.Fingerprint = "SHA256:" + strings.Repeat("C", 43)
			v.Binding.Address = "fixture.local"
		}
		return v, err
	}
	h.service.Discover = func(ctx context.Context, _ access.Subject, m remote.Target, guard control.Guard, do func(*ssh.Client) error) error {
		if err := h.db.Write(ctx, guard); err != nil {
			return err
		}
		return do(&ssh.Client{Conn: dockerProbeConn{engine: "engine-" + m.Binding.NodeID}})
	}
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
	cmd.Env = append(os.Environ(), "TEST_CONTAINER_URL="+srv.URL, "TEST_CONTAINER_LOGIN="+operatorProof().Password, "TEST_CONTAINER_STAGE="+stage, "TEST_CONTAINER_NODE="+id)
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

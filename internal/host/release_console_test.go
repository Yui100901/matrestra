package host

import (
	"context"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	deliveryhttp "github.com/Yui100901/matrestra/internal/modules/delivery/http"
	iamhttp "github.com/Yui100901/matrestra/internal/modules/iam/http"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	projectshttp "github.com/Yui100901/matrestra/internal/modules/projects/http"
)

// Two browser sessions use real cookies, role checks, confirmation tickets,
// the SQL journal and the worker. Only the SSH boundary uses a fixture.
func TestReleaseConsole(t *testing.T) {
	tag := os.Getenv("MATRESTRA_TEST_RELEASE_WEB")
	if tag == "" {
		t.Skip("requires a built console, Node and Chrome")
	}
	if tag != "delivery" && tag != "complete" {
		t.Fatal("unknown assembly")
	}
	t.Run("definition saves", func(t *testing.T) { deliverySavesConsole(t, tag) })
	t.Run("production releases", func(t *testing.T) { productionReleaseConsole(t, tag) })
}

func productionReleaseConsole(t *testing.T, tag string) {
	ctx, cancel := context.WithTimeout(t.Context(), 120*time.Second)
	defer cancel()
	h := newApproval(t)
	h.builderBookmark(t)
	h.changeProject(t, api.ProjectChange{Action: "create", Name: "对照项目"})
	h.operator(t, "deliveryreader", "delivery.read")
	member, _ := h.account(t, "releaseonly")
	role := h.create(t, "纯生产审批", "projects.read", "delivery.read", "delivery.artifacts", "delivery.approve")
	h.bind(t, member, role, projects.Scope(h.target.ProjectID))
	r := router(func() bool { return true })
	mountIdentity(ctx, r, h.s, h.Manager, nil)
	protected := r.With(iamhttp.Protect(h.s))
	projectshttp.Mount(protected, h.service)
	deliveryhttp.Mount(protected, h.svc)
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
		ticker := time.NewTicker(300 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				h.worker.Cycle(t.Context())
			}
		}
	}()
	defer func() { cancel(); <-done }()
	cmd := exec.CommandContext(ctx, "node", "tests/release.mjs")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "TEST_RELEASE_URL="+srv.URL, "TEST_RELEASE_LOGIN="+operatorProof().Password)
	if data, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("console %s: %v\n%s", tag, err, data)
	}
	cancel()
	<-done
	if h.sends != 1 || h.switches != 1 {
		t.Fatal("expected one transfer and activation")
	}
}

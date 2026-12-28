//go:build delivery || complete

package host

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	deliveryhttp "github.com/Yui100901/matrestra/internal/modules/delivery/http"
	enginehttp "github.com/Yui100901/matrestra/internal/modules/engine/http"
	"github.com/Yui100901/matrestra/internal/modules/iam/app"
	iamhttp "github.com/Yui100901/matrestra/internal/modules/iam/http"
	projectshttp "github.com/Yui100901/matrestra/internal/modules/projects/http"
)

// End-to-end through the actual HTTP handlers and graph worker. The only
// simulated boundary is the two deployment machines, both held in memory.
func singleDeployRetryConsole(t *testing.T, tag string) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	h := newRetryLab(t, "production", "health")
	h.fault = ""
	h.bus.Now = time.Now
	if err := h.s.ConfigureAuthenticator(h.keyFor(t, app.AuthenticatorKey)); err != nil {
		t.Fatal(err)
	}
	r := router(func() bool { return true })
	mountIdentity(ctx, r, h.s, h.Manager, nil)
	protected := r.With(iamhttp.Protect(h.s))
	projectshttp.Mount(protected, h.service)
	deliveryhttp.Mount(protected, h.svc)
	enginehttp.Mount(protected, h.g)
	dir := filepath.Join("..", "..", "web")
	root, err := mountConsole(r, filepath.Join(dir, "dist-"+tag))
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.ServeHTTP(w, req)
		if req.URL.Path == api.Path("graphRetryDeploy") && req.Method == http.MethodPost {
			for range 4 {
				h.worker.Cycle(ctx)
			}
		}
	}))
	defer srv.Close()
	cmd := exec.CommandContext(ctx, "node", "tests/deploy-retry-live.mjs")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "TEST_RETRY_URL="+srv.URL, "TEST_RETRY_LOGIN="+operatorProof().Password,
		"TEST_RETRY_PROJECT="+h.file.ProjectID, "TEST_RETRY_CHAIN="+h.batch.GraphID,
		"TEST_RETRY_BATCH="+h.batch.ID, "TEST_RETRY_OP="+h.ref.Operation, "TEST_RETRY_FILE="+h.file.ID)
	data, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("retry %s: %v\n%s", tag, err, data)
	}
	if !slices.Equal(h.writes, []string{"second.stage", "second.activate"}) {
		t.Fatal("wrong deployment", h.writes)
	}
	t.Log(string(data))
}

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
	iamhttp "github.com/Yui100901/matrestra/internal/modules/iam/http"
	nodeshttp "github.com/Yui100901/matrestra/internal/modules/nodes/http"
	opshttp "github.com/Yui100901/matrestra/internal/modules/ops/http"
)

// The catalogue, frozen group, run, worker and authorization are local and
// live. Only the SSH adapter is replaced by the fixture.
func TestOpsWorkflowConsole(t *testing.T) {
	tag := os.Getenv("MATRESTRA_TEST_OPS_WEB")
	if tag == "" {
		t.Skip("requires a built console, Node and Chrome")
	}
	if tag != "ops" && tag != "complete" {
		t.Fatal("unexpected assembly")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 110*time.Second)
	defer cancel()
	h := groupedOps(t, 4)
	d := h.definition()
	h.fail, h.unknown = d.Nodes[1], d.Nodes[2]
	id := applyOps(t, h.svc, h.actor, api.OpsChange{Action: "run", Definition: d}).RunID
	h.cycle(t, id)
	before := h.cycle(t, id)
	if before.Summary.Unconfirmed != 1 || before.Summary.Failed != 1 || len(h.calls) != 3 {
		t.Fatal("mixed fixture", before.Summary)
	}
	r := router(func() bool { return true })
	mountIdentity(ctx, r, h.s, h.Manager, nil)
	apiRoot := r.With(iamhttp.Protect(h.s))
	nodeshttp.Mount(apiRoot, h.inventory)
	opshttp.Mount(apiRoot, h.svc)
	dir := filepath.Join("..", "..", "web")
	assets := os.Getenv("MATRESTRA_TEST_OPS_ASSETS")
	if assets == "" {
		assets = filepath.Join(dir, "dist-"+tag)
	}
	root, err := mountConsole(r, assets)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	srv := httptest.NewServer(r)
	defer srv.Close()
	cmd := exec.CommandContext(ctx, "node", "tests/ops-workflow.mjs")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "TEST_OPS_URL="+srv.URL, "TEST_OPS_LOGIN="+operatorProof().Password, "TEST_OPS_RUN="+id)
	if data, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("console %s: %v\n%s", tag, err, data)
	}
	after := h.cycle(t, id)
	if after.Summary != before.Summary || len(h.calls) != 3 {
		t.Fatal("unexpected dispatch", after.Summary)
	}
}

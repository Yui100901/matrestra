package host

import (
	"context"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	iamhttp "github.com/Yui100901/matrestra/internal/modules/iam/http"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/app"
	nodeshttp "github.com/Yui100901/matrestra/internal/modules/nodes/http"
	opshttp "github.com/Yui100901/matrestra/internal/modules/ops/http"
	sshapp "github.com/Yui100901/matrestra/internal/modules/ssh/app"
	sshhttp "github.com/Yui100901/matrestra/internal/modules/ssh/http"
)

// The live browser flow uses the actual node catalogue, permissions, local
// database and task ledger. No worker or SSH connection runs in the browser.
func TestOpsSegmentsConsole(t *testing.T) {
	tag := os.Getenv("MATRESTRA_TEST_OPS_WEB")
	if tag == "" {
		t.Skip("requires a built console, Node and Chrome")
	}
	if tag != "ops" && tag != "complete" {
		t.Fatal("unexpected assembly")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 110*time.Second)
	defer cancel()
	h := groupedOpsFixture(t, 34, true)
	h.exclude[h.servers[0]] = "untrusted"
	r := router(func() bool { return true })
	mountIdentity(ctx, r, h.s, h.Manager, nil)
	apiRoot := r.With(iamhttp.Protect(h.s))
	nodeshttp.Mount(apiRoot, h.inventory)
	opshttp.Mount(apiRoot, h.svc)
	sshhttp.Mount(apiRoot, &sshapp.Service{Runtime: h.runtime(), Resolve: nodes.Resolve, Inventory: nodes.Inventory})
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
	cmd := exec.CommandContext(ctx, "node", "tests/ops-segments.mjs")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "TEST_OPS_URL="+srv.URL, "TEST_OPS_LOGIN="+operatorProof().Password,
		"TEST_OPS_GROUP="+h.group.ID, "TEST_OPS_SNAPSHOT="+h.request.SnapshotID, "TEST_OPS_TAIL="+h.servers[33])
	if data, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("console %s: %v\n%s", tag, err, data)
	}
	list, err := h.svc.List(h.actor)
	if err != nil || len(list.Runs) != 1 || len(h.calls) != 0 {
		t.Fatal("unexpected submission", list.Runs, err)
	}
	detail := h.cycle(t, list.Runs[0].ID)
	if detail.Summary.Status != "success" || !slices.Equal(h.calls, h.servers[33:]) {
		t.Fatal("dispatch escaped selected segment", detail.Summary, h.calls)
	}
}

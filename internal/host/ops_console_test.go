package host

import (
	"context"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	iamhttp "github.com/Yui100901/matrestra/internal/modules/iam/http"
	nodeshttp "github.com/Yui100901/matrestra/internal/modules/nodes/http"
	opshttp "github.com/Yui100901/matrestra/internal/modules/ops/http"
)

func TestOpsRetireConsole(t *testing.T) {
	tag := os.Getenv("MATRESTRA_TEST_OPS_WEB")
	if tag == "" {
		t.Skip("requires a built console, Node and Chrome")
	}
	if tag != "ops" && tag != "complete" {
		t.Fatal("unexpected assembly")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	h := retirementLab(t)
	ch := h.pauseSchedule(t)
	h.replaceSchedule(t, true)
	h.fillRecentHistory(t)
	calls := len(h.calls)
	r := router(func() bool { return true })
	mountIdentity(ctx, r, h.s, h.Manager, nil)
	api := r.With(iamhttp.Protect(h.s))
	nodeshttp.Mount(api, nodeService(h.roleLab))
	opshttp.Mount(api, h.svc)
	dir := filepath.Join("..", "..", "web")
	root, err := mountConsole(r, filepath.Join(dir, "dist-"+tag))
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	srv := httptest.NewServer(r)
	defer srv.Close()
	cmd := exec.CommandContext(ctx, "node", "tests/ops-paused.mjs")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "TEST_OPS_URL="+srv.URL, "TEST_OPS_LOGIN="+operatorProof().Password,
		"TEST_OPS_ADMIN_LOGIN="+testSecret, "TEST_OPS_RUN="+ch.Run.ID)
	if data, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("console %s: %v\n%s", tag, err, data)
	}
	v := h.cycle(t, ch.Run.ID)
	if v.Summary.Stopped != 4 || v.Summary.Revision != ch.Run.Revision+1 || len(h.calls) != calls {
		t.Fatal("unexpected run state", v.Summary, h.calls)
	}
}

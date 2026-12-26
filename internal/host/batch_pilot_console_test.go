//go:build iot || rooms || complete

package host

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	actionshttp "github.com/Yui100901/matrestra/internal/modules/actions/http"
	batcheshttp "github.com/Yui100901/matrestra/internal/modules/batches/http"
	eventshttp "github.com/Yui100901/matrestra/internal/modules/events/http"
	iamhttp "github.com/Yui100901/matrestra/internal/modules/iam/http"
	nodeshttp "github.com/Yui100901/matrestra/internal/modules/nodes/http"
	noticeshttp "github.com/Yui100901/matrestra/internal/modules/notices/http"
	telemetryhttp "github.com/Yui100901/matrestra/internal/modules/telemetry/http"
)

// Optionally inspect the exact same observations, receipts and alerts in
// the console. No browser fixtures replace the API, login or storage.
func (p *lampPilot) console(t *testing.T, normal, fault string, checked bool) {
	t.Helper()
	tag := os.Getenv("MATRESTRA_TEST_BATCH_WEB")
	if tag == "" {
		return
	}
	if tag != "iot" && tag != "complete" {
		t.Fatal("choose iot or complete")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Second)
	defer cancel()
	r := router(func() bool { return true })
	mountIdentity(ctx, r, p.s, p.Manager, nil)
	protected := r.With(iamhttp.Protect(p.s))
	nodeshttp.Mount(protected, nodeService(p.roleLab))
	actionshttp.Mount(protected, controls(t, p.roleLab))
	batcheshttp.Mount(protected, p.svc)
	telemetryhttp.Mount(protected, telemetryService(p.runtime()))
	eventshttp.Mount(protected, eventService(p.runtime()))
	noticeshttp.Mount(protected, noticeService(p.runtime()))
	dir := filepath.Join("..", "..", "web")
	root, err := mountConsole(r, filepath.Join(dir, "dist-"+tag))
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	srv := httptest.NewServer(r)
	defer srv.Close()
	input, err := json.Marshal(map[string]any{"url": srv.URL, "password": operatorProof().Password, "normal": normal, "fault": fault, "checked": checked})
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, "node", "tests/pilot-batches.mjs")
	cmd.Dir, cmd.Stdin = dir, bytes.NewReader(input)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("batch console %s %v\n%s", tag, err, output)
	}
	t.Log(string(output))
}

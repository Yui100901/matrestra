//go:build notifications || complete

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

	iamhttp "github.com/Yui100901/matrestra/internal/modules/iam/http"
	"github.com/Yui100901/matrestra/internal/modules/notifications"
	notificationshttp "github.com/Yui100901/matrestra/internal/modules/notifications/http"
	"github.com/Yui100901/matrestra/internal/modules/notifications/transport"
	"github.com/Yui100901/matrestra/internal/modules/vault"
	vaultapp "github.com/Yui100901/matrestra/internal/modules/vault/app"
	vaulthttp "github.com/Yui100901/matrestra/internal/modules/vault/http"
)

// Only the SMTP peer is simulated. Read the code from that peer via stdin,
// never from an HTTP response, a test route or a browser storage key.
func TestNotificationConsole(t *testing.T) {
	tag := os.Getenv("MATRESTRA_TEST_NOTIFICATION_WEB")
	if tag == "" {
		t.Skip("requires the notifications or complete web build and Chrome")
	}
	if tag != "notifications" && tag != "complete" {
		t.Fatal("unknown assembly")
	}
	h := mailFixture(t, featureFixture(t, vault.Bundle, notifications.Bundle))
	code := h.request(t, h.sender, "operator@example.org")
	h.result = transport.Unknown
	base, start := h.now, time.Now()
	h.bus.Now = func() time.Time { return base.Add(time.Since(start)) }
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	r := router(func() bool { return true })
	mountIdentity(ctx, r, h.s, h.Manager, nil)
	protected := r.With(iamhttp.Protect(h.s))
	vaulthttp.Mount(protected, h.service.Vault.(*vaultapp.Service))
	notificationshttp.Mount(protected, h.service)
	dir := filepath.Join("..", "..", "web")
	root, err := mountConsole(r, filepath.Join(dir, "dist-"+tag))
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	srv := httptest.NewServer(r)
	defer srv.Close()

	h.worker.OnError = func(err error) { t.Error(err) }
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(200 * time.Millisecond)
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
	cmd := exec.CommandContext(ctx, "node", "tests/mail-receipt.mjs")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "TEST_MAIL_URL="+srv.URL, "TEST_MAIL_LOGIN="+operatorProof().Password)
	cmd.Stdin = strings.NewReader(code)
	output, err := cmd.CombinedOutput()
	cancel()
	<-done
	if err != nil {
		t.Fatalf("console %s: %v\n%s", tag, err, output)
	}
	if len(h.sent) != 2 || h.sent[0].Kind != "verify" || h.sent[1].Kind != "test" || h.sent[1].To != "operator@example.org" {
		t.Fatal("expected one verification and one test message, no replay")
	}
	h.latest(t, h.sender, "confirmed")
}

//go:build notifications || complete

package host

import (
	"context"
	"io"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	iamhttp "github.com/Yui100901/matrestra/internal/modules/iam/http"
	"github.com/Yui100901/matrestra/internal/modules/notifications"
	notificationshttp "github.com/Yui100901/matrestra/internal/modules/notifications/http"
	"github.com/Yui100901/matrestra/internal/modules/notifications/transport"
	"github.com/Yui100901/matrestra/internal/modules/vault"
	vaultapp "github.com/Yui100901/matrestra/internal/modules/vault/app"
	vaulthttp "github.com/Yui100901/matrestra/internal/modules/vault/http"
)

type consoleMailbox struct {
	lab   *mailLab
	inbox io.WriteCloser
}

func (m consoleMailbox) Send(ctx context.Context, settings api.SMTP, secret []byte, msg transport.Message) string {
	result := m.lab.Send(ctx, settings, secret, msg)
	if msg.Kind == "verify" && result == transport.Accepted {
		if _, err := io.WriteString(m.inbox, msg.Code); err != nil {
			return transport.Rejected
		}
		if err := m.inbox.Close(); err != nil {
			return transport.Rejected
		}
	}
	if msg.Kind == "test" {
		// The first explicit test fails before acceptance. Only the operator's
		// manual retry may send the same message again and lose its receipt.
		if len(m.lab.sent) == 2 {
			return transport.Rejected
		}
		return transport.Unknown
	}
	return result
}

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
	var h *mailLab
	if tag == "complete" {
		fixture, ok := any(featurePorts{}).(interface{ serviceMailbox(*testing.T) *mailLab })
		if !ok {
			t.Fatal("complete console requires complete host")
		}
		h = fixture.serviceMailbox(t)
	} else {
		h = mailFixture(t, featureFixture(t, vault.Bundle, notifications.Bundle))
	}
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
	cmd := exec.CommandContext(ctx, "node", "tests/mail-receipt.mjs")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "TEST_MAIL_URL="+srv.URL, "TEST_MAIL_LOGIN="+operatorProof().Password, "TEST_MAIL_BUILD="+tag)
	inbox, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	h.service.Sender = consoleMailbox{lab: h, inbox: inbox}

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
	output, err := cmd.CombinedOutput()
	cancel()
	<-done
	if err != nil {
		t.Fatalf("console %s: %v\n%s", tag, err, output)
	}
	if len(h.sent) != 3 || h.sent[0].Kind != "verify" || h.sent[0].To != "operator@example.org" ||
		h.sent[1].Kind != "test" || h.sent[1].To != "operator@example.org" || h.sent[1].ID == "" || h.sent[2] != h.sent[1] {
		t.Fatal("expected one verification and one test with a single manual retry of the original message")
	}
	h.latest(t, h.sender, "confirmed")
}

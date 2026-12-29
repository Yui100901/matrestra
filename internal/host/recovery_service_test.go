package host

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/internal/platform/config"
	"github.com/Yui100901/matrestra/internal/platform/store"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

// Use only test-owned storage and loopback. Keep installation and optional
// adapter settings out of both subprocesses, even on a configured machine.
func TestRecoverySnapshotServerExit(t *testing.T) {
	const crash, check = "matrestra-test-crash", "matrestra-test-restart"
	const interrupted = 42
	mode := os.Args[len(os.Args)-1]
	if mode != crash && mode != check {
		root := t.TempDir()
		if err := config.Keygen(filepath.Join(root, "drill.key")); err != nil {
			t.Fatal(err)
		}
		for _, step := range []string{crash, check} {
			ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestRecoverySnapshotServerExit$", "--", step)
			cmd.Dir = root
			cmd.Env = slices.DeleteFunc(os.Environ(), func(s string) bool {
				name, _, _ := strings.Cut(strings.ToUpper(s), "=")
				return strings.HasPrefix(name, "MATRESTRA_") || name == "ADMIN_PASSWORD"
			})
			started := time.Now()
			out, err := cmd.CombinedOutput()
			cancel()
			var exit *exec.ExitError
			if step == crash {
				if !errors.As(err, &exit) || exit.ExitCode() != interrupted {
					t.Fatalf("expected isolated exit: %v %s", err, out)
				}
			} else if err != nil {
				t.Fatalf("restart failed: %v %s", err, out)
			}
			t.Logf("%s %s", step, time.Since(started))
		}
		return
	}
	ctx := t.Context()
	c := config.Config{Data: "live", KeyFile: "drill.key"}
	if mode == crash {
		if err := os.Mkdir(c.Data, 0700); err != nil {
			t.Fatal(err)
		}
		serveRecoveryFixture(t, c, interrupted)
		t.Fatal("expected process exit")
	}
	// Reopen the identical database normally. Then stop it before backing up.
	serveRecoveryFixture(t, c, 0)
	c.Listen = "127.0.0.1:7331"
	for _, op := range []string{"create", "verify"} {
		if err := Snapshot(ctx, op, "backup", c); err != nil {
			t.Fatal(op, err)
		}
	}
	c.Data = "isolated"
	if err := Snapshot(ctx, "restore", "backup", c); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(c.Data, initialRootFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("initial password copied", err)
	}
	limit, cancel := context.WithTimeout(ctx, 5*time.Second)
	isolated := c
	isolated.Listen = "127.0.0.1:0"
	err := Serve(limit, isolated, io.Discard)
	cancel()
	if err == nil || !strings.Contains(err.Error(), "database isolated") {
		t.Fatal("isolated server accepted traffic", err)
	}
	opts := []string{"--data", c.Data, "--key-file", c.KeyFile}
	var out bytes.Buffer
	if err := Reconcile(ctx, append([]string{"list"}, opts...), &out); err != nil {
		t.Fatal(err)
	}
	var report work.Report
	if json.Unmarshal(out.Bytes(), &report) != nil || !report.Frozen || report.Instance == "" || len(report.Pending) != 0 {
		t.Fatal("unexpected recovery report")
	}
	resume := func(id string) error { return Reconcile(ctx, append([]string{"resume", id}, opts...), io.Discard) }
	if !errors.Is(resume("other"), work.ErrReview) {
		t.Fatal("wrong instance admitted")
	}
	if err := resume(report.Instance); err != nil {
		t.Fatal("resume", err)
	}
	serveRecoveryFixture(t, c, 0)
}

func serveRecoveryFixture(t *testing.T, c config.Config, exit int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	c.Listen = ln.Addr().String()
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- Serve(ctx, c, io.Discard) }()
	client := &http.Client{Timeout: time.Second, Transport: &http.Transport{DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	tick := time.NewTicker(30 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case err := <-done:
			t.Fatal("stopped before ready", err)
		case <-ctx.Done():
			t.Fatal("readiness deadline")
		case <-tick.C:
			res, err := client.Get("http://" + c.Listen + "/readyz")
			if err != nil {
				continue
			}
			res.Body.Close()
			if res.StatusCode != http.StatusOK {
				continue
			}
			if err := Snapshot(ctx, "create", "busy-copy", c); !errors.Is(err, store.ErrInUse) {
				t.Fatal("offline backup while live", err)
			}
			if exit != 0 {
				os.Exit(exit)
			}
			cancel()
			if err := <-done; err != nil {
				t.Fatal("clean shutdown", err)
			}
			return
		}
	}
}

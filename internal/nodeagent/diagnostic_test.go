package nodeagent

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/sdk/terminal"
)

func TestLocalDiagnostics(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "windows" {
		t.Skip("unsupported platform")
	}
	for _, cmd := range []string{"disk", "kernel", "uptime"} {
		v := localDiagnostic(t.Context(), cmd)
		if !v.Valid(cmd) || v.Status != "success" {
			t.Fatal(cmd, v.Status)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if localDiagnostic(ctx, "uptime").Status != "timeout" || localDiagnostic(t.Context(), "other").Status != "failed" {
		t.Fatal("unchecked diagnostic")
	}
}

func TestDiagnosticReconcileAfterRestart(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires a dedicated ACL")
	}
	for _, phase := range []string{"start", "result", "ack"} {
		t.Run(phase, func(t *testing.T) {
			dir := t.TempDir()
			id := terminal.Identity{ID: "node", Capability: 1, KeyVersion: 1}
			const op = "ABCDEFGH234567ABCDEFGH2345"
			lost := errors.New("response lost")
			executed, starts, results, queries := 0, 0, 0, 0
			send := func(_ context.Context, q device.DiagnosticRequest) (device.DiagnosticReply, error) {
				v := device.DiagnosticReply{ID: op, Deadline: time.Now().Add(10 * time.Second).UnixMilli(), Command: "uptime"}
				switch q.Mode {
				case "pull":
					v.Status = "offered"
				case "start":
					starts++
					if phase == "start" {
						return v, lost
					}
					v.Status = "running"
				case "result":
					results++
					if results == 1 {
						return v, lost
					}
					if queries != 1 || phase != "result" || *q.Result.Seconds != 60 {
						t.Fatal("result retransmitted without query")
					}
					v.Status = "success"
				case "query":
					queries++
					v.Status = "unknown"
					if phase == "ack" {
						v.Status = "success"
					}
				default:
					t.Fatal("unexpected mode")
				}
				return v, nil
			}
			read := func(_ context.Context, cmd string) device.DiagnosticResult {
				r, err := previousDiagnostic(dir, id)
				if err != nil || r.ID != op || r.Result != nil || r.Confirmed || cmd != "uptime" {
					t.Fatal("read before durable intent")
				}
				executed++
				seconds := int64(60)
				return device.DiagnosticResult{Status: "success", Seconds: &seconds}
			}
			step := func() error { return (diagnosticClient{dir: dir, id: id, send: send, read: read}).step(t.Context()) }
			if !errors.Is(step(), lost) {
				t.Fatal("missing interruption")
			}
			// A new instance must resolve the old receipt before polling.
			// The simulated server then offers the same command again.
			if err := step(); err != nil && !errors.Is(err, device.ErrInvalid) {
				t.Fatal(err)
			}
			if !errors.Is(step(), device.ErrInvalid) {
				t.Fatal("repeated offer accepted")
			}
			if starts != 1 || queries != 1 || phase == "start" && (executed != 0 || results != 0) ||
				phase != "start" && executed != 1 || phase == "ack" && results != 1 || phase == "result" && results != 2 {
				t.Fatal("unexpected replay", starts, executed, results, queries)
			}
			if _, err := previousDiagnostic(dir, terminal.Identity{ID: "other"}); !errors.Is(err, errState) {
				t.Fatal("wrong identity")
			}
			if err := os.WriteFile(filepath.Join(dir, receiptFile), []byte("{}"), 0600); err != nil {
				t.Fatal(err)
			}
			if !errors.Is(step(), errState) {
				t.Fatal("corrupt receipt")
			}
		})
	}
}

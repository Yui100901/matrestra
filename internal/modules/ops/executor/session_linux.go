package executor

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os/exec"
	"os/signal"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ops/domain/constraints"
	"github.com/Yui100901/matrestra/internal/modules/ops/wire"
	"github.com/Yui100901/matrestra/internal/platform/target"
	"golang.org/x/sys/unix"
)

type sessionCapture struct {
	mu     sync.Mutex
	data   target.Capture
	offset int
}

func (w *sessionCapture) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.data.Write(p)
}

// Never split a key, a UTF-8 code point or a credential across frames.
func (w *sessionCapture) lines() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.data) > target.LogLimit {
		return ""
	}
	n := bytes.LastIndexByte(w.data[w.offset:], '\n') + 1
	complete := w.data[w.offset : w.offset+n]
	if !utf8.Valid(complete) {
		return ""
	}
	w.offset += n
	return string(complete)
}

func commandSession(reader *bufio.Reader, output io.Writer) error {
	header, err := reader.ReadSlice('\n')
	var req wire.Request
	if err != nil || len(header) < 3 || header[0] != '!' || len(header) > (64<<10)+2 ||
		target.Request(bytes.NewReader(header[1:]), &req) != nil || req.Kind != "command" || req.Check ||
		req.Path != "" || req.Content != "" || req.BackupRun != "" || req.RestoreRun != "" || req.RestoreDigest != "" ||
		req.ReloadPath != "" || req.Validation != "" || req.ContentDigest != "" || req.Baseline != "" ||
		!constraints.ValidArgs(req.Args) || req.Timeout < 1 || req.Timeout > 8 {
		return target.ErrUnsafe
	}
	encode := json.NewEncoder(output)
	result := api.OpsResult{Status: "success"}
	// One uploaded helper serves one command. Cancel its detached child
	// group on SSH hangup and keep signal handling until cleanup finishes.
	signals, drop := signal.NotifyContext(context.Background(), unix.SIGHUP, unix.SIGTERM, unix.SIGPIPE)
	defer drop()
	ctx, cancel := context.WithCancel(signals)
	defer cancel()
	closed := make(chan struct{})
	// Stdin belongs to the controller only. Any extra byte, malformed
	// control or disconnect ends the command, never feeds the child.
	go func() {
		_, _ = reader.ReadByte()
		cancel()
		close(closed)
	}()
	finish := func() error {
		if err := encode.Encode(wire.SessionFrame{Result: &result}); err != nil {
			return err
		}
		// Close stdin before exiting SSH. Never treat a truncated final
		// frame or a lost controller as a successful receipt.
		select {
		case <-closed:
			return nil
		case <-time.After(2 * time.Second):
			return target.ErrUnsafe
		}
	}
	if unix.Access(req.Args[0], unix.X_OK) != nil {
		result.Status, result.Exit = "blocked", -1
		return finish()
	}
	var stdout, stderr sessionCapture
	cmd := exec.Command(req.Args[0], req.Args[1:]...)
	cmd.Dir = "/"
	cmd.Env = []string{"PATH=/usr/bin:/bin", "LANG=C.UTF-8"}
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	start := time.Now()
	finished := make(chan error, 1)
	go func() {
		code, expired, err := target.RunContext(ctx, cmd, time.Duration(req.Timeout)*time.Second)
		result.Exit = code
		switch {
		case expired:
			result.Status, result.Exit = "timeout", -1
		case ctx.Err() != nil && (code == -int(unix.SIGKILL) || err == context.Canceled):
			result.Status, result.Exit = "stopped", -1
		case err != nil:
			finished <- err
			return
		case code != 0:
			result.Status, result.Retryable = "failed", code == 75
		}
		result.DurationMs = max(1, time.Since(start).Milliseconds())
		result.Output, result.Stderr = stdout.data.Text(), stderr.data.Text()
		finished <- nil
	}()
	tick := time.NewTicker(350 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case err := <-finished:
			if err != nil {
				return err
			}
			return finish()
		case <-tick.C:
			if err := encode.Encode(wire.SessionFrame{Output: stdout.lines(), Stderr: stderr.lines()}); err != nil {
				cancel()
				<-finished
				return err
			}
		}
	}
}

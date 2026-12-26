// Package agent supervises the optional, one-turn TypeScript adapter.
// This package never receives provider credentials or a database handle.
package agent

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/Yui100901/matrestra/protocol"
)

var (
	ErrNode     = errors.New("node_unavailable")
	ErrMissing  = errors.New("agent_missing")
	ErrVersion  = errors.New("agent_incompatible")
	ErrProtocol = errors.New("agent_invalid")
	ErrFailed   = errors.New("agent_failed")
	ErrBusy     = errors.New("agent_busy")
)

type Input struct{ Mode, Question, Context string }
type Prompt struct{ System, User string }
type Result struct{ Text, Draft string }
type Model func(context.Context, Prompt) (string, error)

type Driver struct {
	node, script string
	slots        chan struct{}
}

// Only host configuration may select executable paths.
func New(node, script string) *Driver {
	return &Driver{node: node, script: script, slots: make(chan struct{}, 4)}
}

func (d *Driver) runtimePath() string {
	node := d.node
	if node == "" {
		node = "node"
	}
	node, err := exec.LookPath(node)
	if err != nil || !filepath.IsAbs(node) {
		return ""
	}
	return node
}
func (d *Driver) scriptPath() string {
	path := filepath.Clean(d.script)
	if !filepath.IsAbs(path) {
		return ""
	}
	script, err := os.Stat(path)
	if err != nil || !script.Mode().IsRegular() || script.Size() == 0 || script.Size() > 2<<20 {
		return ""
	}
	return path
}

// Readiness reports local runtime and script availability independently.
// No process, handshake or provider request is started.
func (d *Driver) Readiness() (bool, bool) {
	return d.runtimePath() != "", d.scriptPath() != ""
}

func (d *Driver) paths() (string, string, error) {
	node := d.runtimePath()
	if node == "" {
		return "", "", ErrNode
	}
	path := d.scriptPath()
	if path == "" {
		return "", "", ErrMissing
	}
	return node, path, nil
}

// Available inspects only local paths. A probe is still required to check compatibility.
func (d *Driver) Available() error {
	_, _, err := d.paths()
	return err
}

// Probe uses no model endpoint, business data, or tool registry.
func (d *Driver) Probe(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	r, err := d.Run(ctx, Input{Mode: "chat", Question: "probe"}, func(context.Context, Prompt) (string, error) { return "ok", nil })
	if err == nil && r.Text != "ok" {
		return ErrProtocol
	}
	return err
}

type diagnostics struct {
	remaining int
	cancel    context.CancelCauseFunc
}

func (s *diagnostics) Write(p []byte) (int, error) {
	s.remaining -= len(p)
	if s.remaining < 0 {
		s.cancel(ErrProtocol)
	}
	return len(p), nil
}

// Run holds no persistent session. SessionID here is an opaque wire nonce.
// Callback failures are returned to the host, never sent back to the adapter.
func (d *Driver) Run(parent context.Context, input Input, model Model) (result Result, err error) {
	if err = parent.Err(); err != nil {
		return Result{}, err
	}
	if (input.Mode != "chat" && input.Mode != "draft" && input.Mode != "diagnosis") || !bounded(input.Question, 16384) || strings.TrimSpace(input.Question) == "" || !bounded(input.Context, 65536) || model == nil {
		return Result{}, ErrProtocol
	}
	node, path, err := d.paths()
	if err != nil {
		return Result{}, err
	}
	select {
	case d.slots <- struct{}{}:
		defer func() { <-d.slots }()
	default:
		return Result{}, ErrBusy
	}
	timeout, release := context.WithTimeout(parent, time.Minute)
	defer release()
	ctx, cancel := context.WithCancelCause(timeout)
	defer cancel(nil)
	cmd := exec.CommandContext(ctx, node, "--permission", "--no-addons", "--disable-proto=throw", "--max-old-space-size=96", path, "--stdio")
	cmd.Dir = filepath.Dir(path)
	// A non-nil empty environment prevents inheritance, including NODE_OPTIONS.
	cmd.Env = []string{}
	cmd.WaitDelay = 500 * time.Millisecond
	cmd.Stderr = &diagnostics{remaining: 4096, cancel: cancel}
	stdin, e := cmd.StdinPipe()
	if e != nil {
		return Result{}, ErrFailed
	}
	defer stdin.Close()
	stdout, e := cmd.StdoutPipe()
	if e != nil {
		return Result{}, ErrFailed
	}
	defer stdout.Close()
	if e = cmd.Start(); e != nil {
		return Result{}, ErrNode
	}
	closePipes := context.AfterFunc(ctx, func() { stdin.Close(); stdout.Close() })
	defer closePipes()
	w := wire{id: protocol.AgentEnvelope{Version: protocol.AgentVersion, RequestID: rand.Text(), SessionID: rand.Text()}, in: bufio.NewReaderSize(stdout, protocol.MaxAgentFrameBytes+1), out: stdin}
	helloTimer := time.AfterFunc(5*time.Second, func() { cancel(context.DeadlineExceeded) })
	defer helloTimer.Stop()
	ready := false
	defer func() {
		if err != nil {
			_ = cmd.Process.Kill()
		}
		stdin.Close()
		waitErr := cmd.Wait()
		if ctx.Err() != nil {
			result = Result{}
			err = context.Cause(ctx)
			return
		}
		if !ready && cmd.ProcessState != nil {
			switch cmd.ProcessState.ExitCode() {
			case 9:
				err = ErrNode
			case 64, 65:
				err = ErrVersion
			}
		}
		if err == nil && waitErr != nil {
			result = Result{}
			err = ErrFailed
		}
	}()
	deadline, _ := ctx.Deadline()
	left := time.Until(deadline).Milliseconds()
	if left < 1 {
		return Result{}, context.DeadlineExceeded
	}
	if err = w.send("hello", map[string]any{"budgetMs": left}); err != nil {
		return Result{}, err
	}
	if _, err = w.receive("ready"); err != nil {
		return Result{}, err
	}
	helloTimer.Stop()
	ready = true
	if err = w.send("prepare", map[string]any{"mode": input.Mode, "question": input.Question, "context": input.Context}); err != nil {
		return Result{}, err
	}
	req, err := w.receive("request", "system", "user")
	if err != nil {
		return Result{}, err
	}
	user, e := fields([]byte(req["user"]), false)
	_, hasContext := user["context"]
	if e != nil || len(user) != 2 || !hasContext || user["question"] != input.Question || user["context"] != input.Context || !bounded(req["system"], 4096) {
		return Result{}, ErrProtocol
	}
	if err = ctx.Err(); err != nil {
		return Result{}, err
	}
	content, err := model(ctx, Prompt{System: req["system"], User: req["user"]})
	if err != nil {
		if ctx.Err() == nil {
			_ = w.send("cancel", nil)
		}
		return Result{}, err
	}
	if !bounded(content, 131072) || strings.TrimSpace(content) == "" {
		return Result{}, ErrProtocol
	}
	if err = w.send("complete", map[string]any{"content": content}); err != nil {
		return Result{}, err
	}
	stdin.Close()
	key := "text"
	if input.Mode == "draft" {
		key = "draft"
	}
	reply, err := w.receive("result", key)
	if err != nil {
		return Result{}, err
	}
	if _, e = w.in.ReadByte(); e != io.EOF {
		return Result{}, ErrProtocol
	}
	if input.Mode == "draft" {
		if reply[key] != content || !strings.HasPrefix(strings.TrimSpace(content), "{") || !json.Valid([]byte(content)) {
			return Result{}, ErrProtocol
		}
		return Result{Draft: content}, nil
	}
	if reply[key] != strings.TrimSpace(content) {
		return Result{}, ErrProtocol
	}
	return Result{Text: reply[key]}, nil
}

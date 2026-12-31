package nodeagent

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/Yui100901/matrestra/internal/nodeagent/metrics"
	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/sdk/terminal"
)

func localDiagnostic(ctx context.Context, cmd string) device.DiagnosticResult {
	r := device.DiagnosticResult{Status: "success"}
	if ctx.Err() != nil {
		return device.DiagnosticResult{Status: "timeout"}
	}
	switch cmd {
	case "uptime":
		if value, ok := uptimeSeconds(); ok {
			r.Seconds = &value
		}
	case "kernel":
		r.System, r.Release = runtime.GOOS, kernelVersion()
	case "disk":
		v := metrics.SystemDisk()
		if v.Status == "ok" {
			r.Percent = &v.Percent
		}
	}
	if ctx.Err() != nil {
		return device.DiagnosticResult{Status: "timeout"}
	}
	if !r.Valid(cmd) {
		return device.DiagnosticResult{Status: "failed"}
	}
	return r
}

const receiptFile = "diagnostic.json"

// Retain a single bounded receipt. A crash between authorization and the
// durable result leaves an intent, never permission to repeat the read.
type localReceipt struct {
	Identity    terminal.Identity
	ID, Command string
	Result      *device.DiagnosticResult
	Confirmed   bool
}

func (r localReceipt) encode() []byte {
	raw, _ := json.Marshal(r)
	data, _ := json.Marshal(struct {
		Receipt  localReceipt
		Checksum [32]byte
	}{r, sha256.Sum256(raw)})
	return data
}
func previousDiagnostic(dir string, id terminal.Identity) (localReceipt, error) {
	path := filepath.Join(dir, receiptFile)
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return localReceipt{}, nil
	}
	if !private(path, false) {
		return localReceipt{}, errState
	}
	data, err := readFile(path, 2048)
	var v struct{ Receipt localReceipt }
	if err != nil || json.Unmarshal(data, &v) != nil {
		return localReceipt{}, errState
	}
	r := v.Receipt
	q := device.DiagnosticRequest{Mode: "query", ID: r.ID}
	if !bytes.Equal(data, r.encode()) || r.Identity != id || !q.Valid() || !device.DiagnosticCommand(r.Command) || r.Result != nil && !r.Result.Valid(r.Command) {
		return localReceipt{}, errState
	}
	return r, nil
}

type diagnosticClient struct {
	dir  string
	id   terminal.Identity
	send func(context.Context, device.DiagnosticRequest) (device.DiagnosticReply, error)
	read func(context.Context, string) device.DiagnosticResult
}

func (c diagnosticClient) confirm(ctx context.Context, r localReceipt) error {
	v, err := c.send(ctx, device.DiagnosticRequest{ID: r.ID, Mode: "result", Result: r.Result})
	if err != nil {
		return err
	}
	if v.ID != r.ID || v.Status != r.Result.Status {
		return device.ErrInvalid
	}
	r.Confirmed = true
	return writePrivate(c.dir, receiptFile, r.encode())
}

func (c diagnosticClient) step(ctx context.Context) error {
	last, err := previousDiagnostic(c.dir, c.id)
	if err != nil {
		return err
	}
	if last.ID != "" && !last.Confirmed {
		v, err := c.send(ctx, device.DiagnosticRequest{Mode: "query", ID: last.ID})
		if err != nil {
			return err
		}
		if v.ID != last.ID {
			return device.ErrInvalid
		}
		if last.Result != nil {
			if v.Status == "running" || v.Status == "unknown" {
				return c.confirm(ctx, last)
			}
			if v.Status != last.Result.Status {
				return device.ErrInvalid
			}
		} else if v.Status == "running" || v.Status == "offered" {
			return nil
		}
		last.Confirmed = true
		if err = writePrivate(c.dir, receiptFile, last.encode()); err != nil {
			return err
		}
	}
	offer, err := c.send(ctx, device.DiagnosticRequest{Mode: "pull"})
	if err != nil || offer.Status != "offered" {
		return err
	}
	start := device.DiagnosticRequest{Mode: "start", ID: offer.ID}
	if !start.Valid() || offer.ID == last.ID || !device.DiagnosticCommand(offer.Command) || offer.Deadline <= time.Now().UnixMilli() {
		return device.ErrInvalid
	}
	r := localReceipt{Identity: c.id, ID: offer.ID, Command: offer.Command}
	if err = writePrivate(c.dir, receiptFile, r.encode()); err != nil {
		return err
	}
	v, err := c.send(ctx, start)
	if err != nil {
		return err
	}
	if v.Status != "running" || v.ID != offer.ID || v.Command != offer.Command || v.Deadline <= time.Now().UnixMilli() {
		return device.ErrInvalid
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	begin := time.Now()
	run, cancel := context.WithDeadline(ctx, minDeadline(begin.Add(8*time.Second), time.UnixMilli(v.Deadline)))
	defer cancel()
	result := c.read(run, offer.Command)
	if !result.Valid(r.Command) {
		return device.ErrInvalid
	}
	r.Result = &result
	if err = writePrivate(c.dir, receiptFile, r.encode()); err != nil {
		return err
	}
	return c.confirm(ctx, r)
}

func minDeadline(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}

func diagnosticLoop(ctx context.Context, client *terminal.Client, dir string, generation int64, fail context.CancelCauseFunc) {
	c := diagnosticClient{dir: dir, id: client.Identity(), read: localDiagnostic, send: func(ctx context.Context, q device.DiagnosticRequest) (device.DiagnosticReply, error) {
		var v device.DiagnosticReply
		if client.Generation() != generation {
			return v, terminal.ErrSession
		}
		call, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		err := client.Invoke(call, "diagnostic", q, &v)
		return v, err
	}}
	for ctx.Err() == nil && client.Generation() == generation {
		err := c.step(ctx)
		if errors.Is(err, errState) {
			fail(errState)
			return
		}
		if errors.Is(err, terminal.ErrSession) {
			return
		}
		delay := 10 * time.Second
		if err != nil {
			delay = time.Minute
		}
		if !pause(ctx, delay) {
			return
		}
	}
}

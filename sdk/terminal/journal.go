package terminal

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"runtime"
	"time"

	"github.com/Yui100901/matrestra/protocol/device"
)

// ErrUncertain means a command was reserved but no complete outcome is
// durable. Reconcile with the actual hardware; never repeat it automatically.
var ErrUncertain = errors.New("action requires reconciliation")

// Journal lives in a private persistent directory owned by one installation.
// Close before removing a test directory. Never expire an entry while its
// operation can still be delivered to this installation.
type Journal struct{ root *os.Root }

func OpenJournal(dir string) (*Journal, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	return &Journal{root}, nil
}
func (j *Journal) Close() error { return j.root.Close() }

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// Reserve with O_EXCL. A truncated file is an uncertain outcome and is
// deliberately never removed or overwritten by an automatic recovery.
func (j *Journal) write(name string, data []byte) error {
	f, err := j.root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	if runtime.GOOS != "windows" {
		d, err := j.root.Open(".")
		if err != nil {
			return err
		}
		return errors.Join(d.Sync(), d.Close())
	}
	return nil
}

// Result returns the saved business reply, not an instruction. A caller can
// resubmit that exact reply after a transport failure without running again.
func (j *Journal) Result(id string) (device.ActionResult, error) {
	var out device.ActionResult
	if !(device.ActionRequest{Mode: "query", OperationID: id}).Valid() {
		return out, device.ErrInvalid
	}
	raw, err := j.root.ReadFile(digest([]byte(id)) + ".result")
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return out, ErrUncertain
		}
		return out, err
	}
	if device.Decode(raw, &out) != nil || !out.ActionRef.Valid() || out.OperationID != id || !out.Execution.Valid() {
		return device.ActionResult{}, ErrUncertain
	}
	return out, nil
}

type Handler func(context.Context, device.Command) device.Execution

func (j *Journal) execute(ctx context.Context, cmd device.Command, fn Handler) (device.ActionResult, error) {
	var out device.ActionResult
	if !cmd.Valid() || fn == nil {
		return out, device.ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	raw, err := json.Marshal(cmd)
	if err != nil {
		return out, err
	}
	name := digest([]byte(cmd.OperationID))
	stamp := []byte(digest(raw))
	if err := j.write(name+".reserved", stamp); err != nil {
		if !errors.Is(err, os.ErrExist) {
			return out, err
		}
		prior, err := j.root.ReadFile(name + ".reserved")
		if err != nil || len(prior) != len(stamp) {
			return out, ErrUncertain
		}
		if !bytes.Equal(prior, stamp) {
			return out, device.ErrInvalid
		}
		result, err := j.Result(cmd.OperationID)
		if err == nil && result.ActionRef != cmd.ActionRef {
			return out, ErrUncertain
		}
		return result, err
	}
	if err := ctx.Err(); err != nil {
		return out, ErrUncertain
	}
	out = device.ActionResult{ActionRef: cmd.ActionRef, Execution: fn(ctx, cmd)}
	if !out.Execution.Valid() {
		return device.ActionResult{}, ErrUncertain
	}
	raw, err = json.Marshal(out)
	if err != nil {
		return device.ActionResult{}, ErrUncertain
	}
	if err := j.write(name+".result", raw); err != nil {
		return device.ActionResult{}, errors.Join(ErrUncertain, err)
	}
	return out, nil
}

// HandleNext consumes at most one authenticated command. An empty OperationID
// with no error means idle. If reporting fails, the returned operation ID is
// still available for Result and QueryAction.
func (c *Client) HandleNext(ctx context.Context, j *Journal, fn Handler) (device.ActionState, error) {
	var state device.ActionState
	if j == nil || fn == nil {
		return state, device.ErrInvalid
	}
	v, err := c.PullAction(ctx)
	if err != nil || v == nil {
		return state, err
	}
	state.OperationID = v.OperationID
	ack, err := c.ReceiveAction(ctx, v.ActionRef)
	if err != nil {
		return state, err
	}
	if ack.State != "received" {
		return ack, nil
	}
	c.mu.Lock()
	valid := c.generation == v.Generation && c.identity.ID == v.DeviceID && c.session != ""
	left := v.Deadline - c.now().UnixMilli()
	c.mu.Unlock()
	if !valid || left <= 0 {
		return ack, ErrUncertain
	}
	run, cancel := context.WithTimeout(ctx, time.Duration(left)*time.Millisecond)
	defer cancel()
	result, err := j.execute(run, *v, fn)
	if err != nil {
		return ack, err
	}
	final, err := c.ReportResult(ctx, result)
	if err != nil {
		return ack, err
	}
	return final, nil
}

package terminal

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/protocol/device"
)

func exampleCommand() device.Command {
	return device.Command{ActionRef: device.ActionRef{OperationID: rand.Text(), Target: rand.Text(), Attempt: rand.Text(), Generation: 2},
		DeviceID: rand.Text(), Capability: 1, Action: "dim", Inputs: json.RawMessage(`{"brightness":60}`), Deadline: time.Now().Add(time.Minute).UnixMilli()}
}

func TestJournalDuplicateAndRestart(t *testing.T) {
	dir := t.TempDir()
	j, err := OpenJournal(dir)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exampleCommand()
	var calls atomic.Int32
	fn := func(context.Context, device.Command) device.Execution {
		calls.Add(1)
		return device.Execution{Outcome: "succeeded", Outputs: json.RawMessage("{}")}
	}
	var group sync.WaitGroup
	for range 8 {
		group.Go(func() {
			r, err := j.execute(t.Context(), cmd, fn)
			if !errors.Is(err, ErrUncertain) && (err != nil || r.Outcome != "succeeded") {
				t.Errorf("%v %v", r, err)
			}
		})
	}
	group.Wait()
	if err := j.Close(); err != nil {
		t.Fatal(err)
	}
	j, err = OpenJournal(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer j.Close()
	r, err := j.execute(t.Context(), cmd, fn)
	if err != nil || r.Outcome != "succeeded" || r.ActionRef != cmd.ActionRef {
		t.Fatal(r, err)
	}
	changed := cmd
	changed.Inputs = json.RawMessage(`{"brightness":59}`)
	if _, err := j.execute(t.Context(), changed, fn); !errors.Is(err, device.ErrInvalid) {
		t.Fatal(err)
	}
	changed = cmd
	changed.Attempt = rand.Text()
	if _, err := j.execute(t.Context(), changed, fn); !errors.Is(err, device.ErrInvalid) {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatal(calls.Load())
	}
}

func TestJournalInterruptionRequiresReconciliation(t *testing.T) {
	dir := t.TempDir()
	j, err := OpenJournal(dir)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exampleCommand()
	calls := 0
	fn := func(context.Context, device.Command) device.Execution { calls++; return device.Execution{} }
	if _, err := j.execute(t.Context(), cmd, fn); !errors.Is(err, ErrUncertain) {
		t.Fatal(err)
	}
	if err := j.Close(); err != nil {
		t.Fatal(err)
	}
	j, err = OpenJournal(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer j.Close()
	if _, err := j.execute(t.Context(), cmd, fn); !errors.Is(err, ErrUncertain) || calls != 1 {
		t.Fatal(calls, err)
	}
	if _, err := j.Result(cmd.OperationID); !errors.Is(err, ErrUncertain) {
		t.Fatal(err)
	}
}

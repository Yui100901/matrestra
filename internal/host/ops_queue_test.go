package host

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	op "github.com/Yui100901/matrestra/internal/modules/ops/app"
	"github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func TestOpsCommandSessionFourWorkersShareHosts(t *testing.T) {
	r := operations(t)
	_, other, _ := r.operator(t, "secondop", "ops.read", "ops.command", "ssh.read", "ssh.use")
	freeze := r.svc.Freeze
	r.svc.Freeze = func(ctx context.Context, tx *sql.Tx, a access.Subject, node string) (contract.Target, error) {
		target, err := freeze(ctx, tx, a, node)
		if node == "alias" {
			target.Binding.Trusted.Fingerprint = "host-a"
			target.Binding.User = "second"
		}
		return target, err
	}
	nodes := []string{"a", "alias", "a", "a", "b", "c", "d"}
	var runs []string
	for i, node := range nodes {
		actor := r.actor
		if i == 1 {
			actor = other
		}
		ch := sessionChange("new", fmt.Sprintf("880b3eee-f501-4b0b-b38e-11b52a089b%02d", i), node)
		if i == 2 {
			ch.Session = "" // ordinary operations share the same host limit
		}
		runs = append(runs, applyOps(t, r.svc, actor, ch).RunID)
	}
	entered := make(chan string, len(nodes))
	release := make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	invoke := r.svc.Invoke
	r.svc.Invoke = func(ctx context.Context, c op.Call, guard op.Guard) (api.OpsResult, error) {
		if !c.Check {
			entered <- c.RunID
			select {
			case <-release:
			case <-ctx.Done():
				return api.OpsResult{}, ctx.Err()
			}
		}
		return invoke(ctx, c, guard)
	}
	var workers sync.WaitGroup
	defer func() {
		unblock()
		workers.Wait()
	}()
	for range 4 {
		w := work.NewWorker(r.bus)
		w.OnError = func(err error) { t.Error(err) }
		r.svc.Register(w)
		workers.Go(func() { w.Cycle(t.Context()) })
	}
	expected := []string{runs[0], runs[4], runs[5], runs[6]}
	for len(expected) > 0 {
		select {
		case id := <-entered:
			i := slices.Index(expected, id)
			if i < 0 {
				t.Fatalf("concurrent dispatch to busy host from run %d", slices.Index(runs, id))
			}
			expected = slices.Delete(expected, i, i+1)
		case <-time.After(8 * time.Second):
			t.Fatal("independent work could not use all four slots")
		}
	}
	waiting, err := r.svc.CommandSession(other, api.OpsSessionQuery{Run: runs[1]})
	if err != nil || !waiting.Queued || len(waiting.Echo) != 0 || len(waiting.Busy) != 1 || waiting.Busy[0].Run != runs[1] {
		t.Fatal("wrong pending session or foreign reservation", err)
	}
	if _, err := r.bus.Claim(t.Context(), "extra", time.Minute); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("leased work for a busy host", err)
	}
	unblock()
	workers.Wait()
	for i := 1; i <= 3; i++ {
		r.worker.Cycle(t.Context())
		select {
		case id := <-entered:
			if id != runs[i] {
				t.Fatal("out of order", i, slices.Index(runs, id))
			}
		default:
			t.Fatal("missing dispatch", i)
		}
	}
	if len(r.calls) != len(nodes) {
		t.Fatal("duplicate or missing command", r.calls)
	}
}

func TestOpsCommandSessionStopRechecksBatchReservation(t *testing.T) {
	for _, claimed := range []bool{false, true} {
		t.Run(fmt.Sprintf("claimed=%t", claimed), func(t *testing.T) {
			r := operations(t)
			ctx := t.Context()
			// Hold b so stopping a can never promote b into an unreserved slot.
			owner := applyOps(t, r.svc, r.actor, sessionChange("new", "880b3eee-f501-4b0b-b38e-11b52a089c01", "b")).RunID
			lease, err := r.bus.Claim(ctx, "owner", time.Minute)
			if err != nil || lease.Target != owner {
				t.Fatal("missing owner", err)
			}
			ch := sessionChange("new", "880b3eee-f501-4b0b-b38e-11b52a089c02", "a", "b")
			ch.Definition.Batches = []int{1, 1}
			id := applyOps(t, r.svc, r.actor, ch).RunID
			var wave work.Job
			if claimed {
				wave, err = r.bus.Claim(ctx, "wave", time.Minute)
				if err != nil || wave.Target != id {
					t.Fatal("reserved a future wave too early", err)
				}
			}
			if stop, err := r.svc.CommandStop(r.actor, api.OpsCommandStop{Run: id, Node: "a"}); err != nil || stop.Accepted != 1 {
				t.Fatal(stop, err)
			}
			finish := func(j work.Job) {
				t.Helper()
				handler := r.worker.Handlers[work.Route{Module: "ops", Name: "batch"}]
				commit, err := handler(ctx, j)
				if err != nil {
					t.Fatal(err)
				}
				if err := r.bus.Finish(ctx, j, commit); err != nil {
					t.Fatal(err)
				}
			}
			if claimed {
				finish(wave)
			}
			if _, err := r.bus.Claim(ctx, "extra", time.Minute); !errors.Is(err, sql.ErrNoRows) || len(r.calls) != 0 {
				t.Fatal("promoted b behind an active lease", r.calls, err)
			}
			finish(lease)
			out := r.cycle(t, id)
			if out.Summary.Status != "stopped" || out.Results[0].Attempt != 0 || out.Results[1].Status != "success" || !slices.Equal(r.calls, []string{"b", "b"}) {
				t.Fatal("incorrect stop or continuation", out.Summary, r.calls)
			}
		})
	}
}

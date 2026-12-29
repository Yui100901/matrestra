package work

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"
)

var scopedBatch = Spec{"platform", "batch", Retry, Normal}

func enqueueResources(t *testing.T, b *Bus, owner Trace, keys ...string) string {
	t.Helper()
	var id string
	err := b.DB.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		var err error
		id, err = b.Enqueue(ctx, tx, owner, scopedBatch, b.Now())
		if err != nil {
			return err
		}
		return b.SetQueuedResources(ctx, tx, owner, Route{"platform", "batch"}, id, keys)
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func claimResource(t *testing.T, b *Bus, want string) Job {
	t.Helper()
	j, err := b.Claim(t.Context(), "worker", time.Minute)
	if want == "" {
		if !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("expected no eligible work, got %q, %v", j.ID, err)
		}
	} else if err != nil || j.ID != want {
		t.Fatalf("claimed %q, want %q, error %v", j.ID, want, err)
	}
	return j
}

func TestResourceQueueFairnessAndRestart(t *testing.T) {
	b, reopen := fresh(t)
	ctx := t.Context()
	other := trace
	other.Space, other.Actor = "west", "second"
	// All jobs have the same due and creation millisecond. A+B must not
	// starve behind a stream of newer work for B, even from another space.
	first := enqueueResources(t, b, trace, "machine-a")
	pair := enqueueResources(t, b, other, "machine-a", "machine-b")
	next := enqueueResources(t, b, trace, "machine-b")
	last := enqueueResources(t, b, trace, "machine-a")
	free := enqueueResources(t, b, other, "machine-c")
	ack, err := b.Submit(ctx, trace, Spec{"platform", "receipt", Manual, Receipt})
	if err != nil {
		t.Fatal(err)
	}
	claimResource(t, b, ack)
	owner := claimResource(t, b, first)
	if err := b.DB.Close(); err != nil {
		t.Fatal(err)
	}
	b = reopen()
	claimResource(t, b, free)
	claimResource(t, b, "")
	count(t, b, "jobs WHERE state='queued' AND attempts=0 AND generation=0 AND holder=''", 3)
	count(t, b, "audit_records WHERE action='job.lease'", 3)
	if err := b.Finish(ctx, owner, nil); err != nil {
		t.Fatal(err)
	}
	both := claimResource(t, b, pair)
	claimResource(t, b, "")
	if err := b.Finish(ctx, both, nil); err != nil {
		t.Fatal(err)
	}
	claimResource(t, b, next)
	claimResource(t, b, last)
}

func TestResourceQueueLeaseAndCancellation(t *testing.T) {
	b, _ := fresh(t)
	ctx := t.Context()
	first := enqueueResources(t, b, trace, "private-host-identity")
	second := enqueueResources(t, b, trace, "private-host-identity")
	route := Route{scopedBatch.Module, scopedBatch.Kind}
	change := func(owner Trace, keys ...string) error {
		return b.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
			return b.SetQueuedResources(ctx, tx, owner, route, first, keys)
		})
	}
	var raw string
	if err := b.DB.Read().QueryRowContext(ctx, "SELECT resource_keys FROM jobs WHERE id=?", first).Scan(&raw); err != nil || raw == "" || strings.Contains(raw, "private-host-identity") {
		t.Fatal("resource identity persisted in clear or missing", err)
	}
	wrong := trace
	wrong.Cause = "different"
	if !errors.Is(change(wrong), ErrLease) || !errors.Is(change(trace, "a", "a"), ErrInvalid) || !errors.Is(change(trace, ""), ErrInvalid) {
		t.Fatal("invalid resource change accepted")
	}
	stale := claimResource(t, b, first)
	if !errors.Is(change(trace), ErrLease) {
		t.Fatal("leased ownership changed")
	}
	claimResource(t, b, "")
	now := b.Now().Add(time.Minute)
	b.Now = func() time.Time { return now }
	secondLease := claimResource(t, b, second)
	claimResource(t, b, "")
	if !errors.Is(b.Finish(ctx, stale, nil), ErrLease) {
		t.Fatal("old lease released its successor")
	}
	if err := b.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		return b.CancelQueued(ctx, tx, trace, route, first)
	}); err != nil {
		t.Fatal(err)
	}
	if err := b.Finish(ctx, secondLease, nil); err != nil {
		t.Fatal(err)
	}
	claimResource(t, b, "")
	count(t, b, "audit_records WHERE action='job.lost'", 1)
	count(t, b, "audit_records WHERE action='job.cancel'", 1)
}

func TestResourceQueueDrainsLegacyJobs(t *testing.T) {
	b, _ := fresh(t)
	ctx := t.Context()
	old := enqueueResources(t, b, trace, "a")
	if err := b.DB.Write(ctx, exec("UPDATE jobs SET resource_keys=NULL")); err != nil {
		t.Fatal(err)
	}
	newer := enqueueResources(t, b, trace, "b")
	lease := claimResource(t, b, old)
	claimResource(t, b, "")
	if err := b.Finish(ctx, lease, nil); err != nil {
		t.Fatal(err)
	}
	claimResource(t, b, newer)
}

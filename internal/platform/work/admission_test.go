package work

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"
)

func TestAdmissionLease(t *testing.T) {
	b, _ := fresh(t)
	b.Gate = func(context.Context, *sql.Tx, string) error { return nil }
	now := b.Now()
	b.Now = func() time.Time { return now }
	ctx := t.Context()
	if _, err := b.Submit(ctx, trace, Spec{"engine", "step", Retry, Normal}); err != nil {
		t.Fatal(err)
	}
	j, err := b.Claim(ctx, "one", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	bad := j
	bad.Target += "other"
	if err := b.Admit(ctx, bad, exec("INSERT INTO effects VALUES('forged')")); !errors.Is(err, ErrLease) {
		t.Fatal(err)
	}
	err = b.Admit(ctx, j, func(ctx context.Context, tx *sql.Tx) error {
		now = now.Add(time.Second)
		return exec("INSERT INTO effects VALUES('late')")(ctx, tx)
	})
	if !errors.Is(err, ErrLease) {
		t.Fatal(err)
	}
	count(t, b, "effects", 0)
	next, err := b.Claim(ctx, "two", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Admit(ctx, j, exec("INSERT INTO effects VALUES('stale')")); !errors.Is(err, ErrLease) {
		t.Fatal(err)
	}
	if err := b.Admit(ctx, next, exec("INSERT INTO effects VALUES('admitted')")); err != nil {
		t.Fatal(err)
	}
	if err := b.Finish(ctx, next, nil); err != nil {
		t.Fatal(err)
	}
	count(t, b, "effects", 1)
}

func TestBoundedWorkerSlots(t *testing.T) {
	b, _ := fresh(t)
	w := NewWorker(b)
	w.Parallelism = 2
	w.Poll = 5 * time.Millisecond
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	started, release, done := make(chan string, 3), make(chan struct{}), make(chan struct{})
	w.Handlers[Route{"engine", "step"}] = func(ctx context.Context, j Job) (Command, error) {
		started <- j.ID
		select {
		case <-release:
			return nil, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	for range 3 {
		if _, err := b.Submit(ctx, trace, Spec{"engine", "step", Retry, Normal}); err != nil {
			t.Fatal(err)
		}
	}
	go func() { defer close(done); w.Run(ctx) }()
	defer func() { cancel(); <-done }()
	for range 2 {
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal("no parallel admission")
		}
	}
	count(t, b, "jobs WHERE state='leased'", 2)
	count(t, b, "jobs WHERE state='queued'", 1)
	close(release)
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("slot not released")
	}
}

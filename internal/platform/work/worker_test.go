package work

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"
)

func TestScheduledTick(t *testing.T) {
	b, _ := fresh(t)
	ctx := t.Context()
	now := b.Now()
	b.Now = func() time.Time { return now }
	s := Schedule{ID: "check", Spec: Spec{"platform", "check", Retry, Normal}, Every: time.Minute}
	w := NewWorker(b)
	w.Timers = []Schedule{s}
	w.Handlers[Route{"platform", "check"}] = func(ctx context.Context, j Job) (Command, error) {
		// A separate write would deadlock if handlers ran in the claim transaction.
		return exec("INSERT INTO effects VALUES('commit')"), b.DB.Write(ctx, exec("INSERT INTO effects VALUES('external')"))
	}
	w.OnError = func(err error) { t.Error(err) }
	w.Cycle(ctx)
	count(t, b, "jobs", 0)
	now = now.Add(10 * time.Minute)
	w.Cycle(ctx)
	w.Cycle(ctx)
	count(t, b, "jobs WHERE state='done'", 1)
	count(t, b, "effects", 2)
	b.Gate = func(context.Context, *sql.Tx, string) error { return ErrUnavailable }
	now = now.Add(time.Hour)
	w.Cycle(ctx)
	b.Gate = nil
	w.Cycle(ctx)
	count(t, b, "jobs", 1)
}

func TestRestoredWorkRequiresReconciliation(t *testing.T) {
	b, _ := fresh(t)
	ctx := t.Context()
	if _, err := b.Submit(ctx, trace, Spec{"platform", "action", Query, Receipt}); err != nil {
		t.Fatal(err)
	}
	j, err := b.Claim(ctx, "local", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Change(ctx, trace, "update", exec("SELECT 1"), event); err != nil {
		t.Fatal(err)
	}
	if err := b.DB.Write(ctx, exec("UPDATE platform_instance SET frozen=1")); err != nil {
		t.Fatal(err)
	}
	report, err := b.Report(ctx)
	if err != nil || !report.Frozen || report.Metrics.Pending != 1 || report.Metrics.Leased != 1 || len(report.Pending) != 2 {
		t.Fatal(report, err)
	}
	if !errors.Is(b.Resume(ctx, report.Instance), ErrReview) {
		t.Fatal("resumed before reconciliation")
	}
	if _, err := b.Claim(ctx, "worker", time.Second); !errors.Is(err, ErrFrozen) {
		t.Fatal(err)
	}
	if !errors.Is(b.Finish(ctx, j, nil), ErrFrozen) {
		t.Fatal("stale write allowed")
	}
	for _, item := range report.Pending {
		if err := b.Reconcile(ctx, item, item.Kind == "event"); err != nil {
			t.Fatal(err)
		}
		if !errors.Is(b.Reconcile(ctx, item, false), ErrReview) {
			t.Fatal("repeated decision allowed")
		}
	}
	if !errors.Is(b.Resume(ctx, "wrong"), ErrReview) {
		t.Fatal("different instance")
	}
	if err := b.Resume(ctx, report.Instance); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(b.Finish(ctx, j, nil), ErrLease) {
		t.Fatal("old generation")
	}
	if _, err := b.Claim(ctx, "worker", time.Second); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	count(t, b, "jobs WHERE state='failed'", 1)
	count(t, b, "inbox", 1)
	count(t, b, "audit_records WHERE action LIKE 'reconcile.%'", 3)
}

func TestEmbeddedWorker(t *testing.T) {
	b, _ := fresh(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	w := NewWorker(b)
	w.Poll = 10 * time.Millisecond
	w.Lease = time.Second
	w.Handlers[Route{"platform", "check"}] = func(_ context.Context, j Job) (Command, error) {
		return exec("INSERT INTO effects VALUES('ok')"), nil
	}
	if _, err := b.Submit(ctx, trace, Spec{"platform", "check", Retry, Normal}); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { defer close(done); w.Run(ctx) }()
	deadline := time.After(4 * time.Second)
	for {
		var n int
		if err := b.DB.Read().QueryRow("SELECT count(*) FROM effects").Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n == 1 {
			break
		}
		select {
		case <-deadline:
			t.Fatal("job not consumed")
		case <-time.After(5 * time.Millisecond):
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("worker did not stop")
	}
}

func TestRetryCeilingAndMetrics(t *testing.T) {
	b, _ := fresh(t)
	ctx := t.Context()
	b.MaxAttempts = 2
	now := b.Now()
	b.Now = func() time.Time { return now }
	if _, err := b.Submit(ctx, trace, Spec{"platform", "check", Retry, Normal}); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Minute)
	m, err := b.Metrics(ctx)
	if err != nil || m.OldestWaitMS != 60000 || m.Queued != 1 {
		t.Fatal(m, err)
	}
	for range 2 {
		j, err := b.Claim(ctx, "worker", time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		if err := b.Fail(ctx, j); err != nil {
			t.Fatal(err)
		}
		now = now.Add(time.Hour)
	}
	if _, err := b.Claim(ctx, "worker", time.Minute); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	m, err = b.Metrics(ctx)
	if err != nil || m.Review != 1 || m.Failures != 2 {
		t.Fatal(m, err)
	}
}

package work

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestIdlePollReadsAndReports(t *testing.T) {
	b, _ := fresh(t)
	ctx := t.Context()
	w := NewWorker(b)
	secret := errors.New("private event data")
	w.Consumers[Route{"platform", "count"}] = func(context.Context, *sql.Tx, Message) error { return secret }
	w.Handlers[Route{"platform", "check"}] = func(context.Context, Job) (Command, error) { return nil, secret }
	var phases []string
	w.OnError = func(err error) {
		var report *CycleError
		if !errors.As(err, &report) || strings.Contains(err.Error(), "private") {
			t.Fatalf("unsafe worker report %q", err)
		}
		if !errors.Is(err, secret) {
			t.Fatalf("lost original error %q", err)
		}
		phases = append(phases, report.Phase())
	}
	// A nested writer here would time out. An idle pass only needs a reader.
	if err := b.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		before := b.DB.Stats()
		w.Cycle(ctx)
		after := b.DB.Stats()
		if before.Writes.WaitCount != after.Writes.WaitCount || before.FailedWrites != after.FailedWrites || len(phases) != 0 {
			t.Fatal("idle polling requested a writer")
		}
		if err := b.Publish(ctx, tx, trace, event); err != nil {
			return err
		}
		_, err := b.Enqueue(ctx, tx, trace, Spec{"platform", "check", Manual, Normal}, b.Now())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	w.Cycle(ctx)
	if len(phases) != 2 || phases[0] != "deliver" || phases[1] != "execute" {
		t.Fatal(phases)
	}
	report, err := b.Report(ctx)
	if err != nil || report.Metrics.Review != 1 || report.Metrics.Pending != 1 {
		t.Fatal(report.Metrics, err)
	}
}

func TestIdlePollRecoversExpiredLeases(t *testing.T) {
	b, _ := fresh(t)
	ctx := t.Context()
	if err := b.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := b.Enqueue(ctx, tx, trace, Spec{"platform", "check", Manual, Normal}, b.Now())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	j, err := b.Claim(ctx, "gone", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	now := b.Now().Add(2 * time.Second)
	b.Now = func() time.Time { return now }
	w := NewWorker(b)
	w.OnError = func(err error) { t.Error(err) }
	w.Cycle(ctx)
	report, err := b.Report(ctx)
	if err != nil || len(report.Pending) != 1 || report.Pending[0].ID != j.ID || report.Metrics.Review != 1 || report.Metrics.Lost != 1 {
		t.Fatal(report, err)
	}
}

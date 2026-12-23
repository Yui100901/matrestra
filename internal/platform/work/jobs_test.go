package work

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestGenerationFence(t *testing.T) {
	b, _ := fresh(t)
	ctx := t.Context()
	now := b.Now()
	b.Now = func() time.Time { return now }
	_, err := b.Submit(ctx, trace, Spec{"platform", "sample", Retry, Normal})
	if err != nil {
		t.Fatal(err)
	}
	lease, err := b.Claim(ctx, "replica", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Minute / 2)
	if err := b.Renew(ctx, lease, time.Minute); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Minute / 2)
	if _, err := b.Claim(ctx, "replica", time.Minute); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	now = now.Add(time.Minute / 2)
	second, err := b.Claim(ctx, "replica", time.Minute)
	if err != nil || second.ID != lease.ID || second.Generation <= lease.Generation {
		t.Fatal(second, err)
	}
	if !errors.Is(b.Renew(ctx, lease, time.Minute), ErrLease) {
		t.Fatal("late renewal")
	}
	if !errors.Is(b.Finish(ctx, lease, exec("INSERT INTO effects VALUES('late')")), ErrLease) {
		t.Fatal("late command")
	}
	if !errors.Is(b.Fail(ctx, lease), ErrLease) {
		t.Fatal("late failure")
	}
	if err := b.Finish(ctx, second, func(ctx context.Context, tx *sql.Tx) error {
		now = now.Add(time.Minute)
		return exec("INSERT INTO effects VALUES('late')")(ctx, tx)
	}); !errors.Is(err, ErrLease) {
		t.Fatal(err)
	}
	count(t, b, "effects", 0)
	third, err := b.Claim(ctx, "other", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Finish(ctx, third, exec("INSERT INTO effects VALUES('done')")); err != nil {
		t.Fatal(err)
	}
	count(t, b, "effects", 1)
	count(t, b, "audit_records WHERE action='job.lost'", 2)
}

func TestLocalRejectionRollsBackAndTerminates(t *testing.T) {
	b, _ := fresh(t)
	ctx := t.Context()
	if _, err := b.Submit(ctx, trace, Spec{"platform", "local", Retry, Normal}); err != nil {
		t.Fatal(err)
	}
	j, err := b.Claim(ctx, "worker", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Finish(ctx, j, func(ctx context.Context, tx *sql.Tx) error {
		if err := exec("INSERT INTO effects VALUES('partial')")(ctx, tx); err != nil {
			return err
		}
		return ErrRejected
	}); err != nil {
		t.Fatal(err)
	}
	count(t, b, "effects", 0)
	count(t, b, "jobs WHERE state='failed' AND holder='' AND lease_until=0", 1)
	count(t, b, "audit_records WHERE action='job.reject' AND outcome='denied'", 1)
	count(t, b, "audit_records WHERE action='job.done'", 0)
	if _, err := b.Claim(ctx, "other", time.Minute); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("denied job was replayed", err)
	}
}

func TestUnknownIsNotResent(t *testing.T) {
	b, reopen := fresh(t)
	ctx := t.Context()
	for _, mode := range []string{Query, Manual} {
		if _, err := b.Submit(ctx, trace, Spec{"platform", "external", mode, Normal}); err != nil {
			t.Fatal(err)
		}
		if _, err := b.Claim(ctx, "worker", time.Second); err != nil {
			t.Fatal(err)
		}
	}
	if err := b.DB.Close(); err != nil {
		t.Fatal(err)
	}
	b = reopen()
	now := b.Now().Add(time.Minute)
	b.Now = func() time.Time { return now }
	if _, err := b.Claim(ctx, "worker", time.Minute); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("automatic replay", err)
	}
	count(t, b, "jobs WHERE state='review'", 1)
	count(t, b, "jobs WHERE state='verify'", 1)
}

func TestQueuePriorityAndConcurrency(t *testing.T) {
	b, _ := fresh(t)
	ctx := t.Context()
	b.Limit = 3
	for _, priority := range []int{Normal, Heartbeat, Normal, Receipt, Receipt} {
		_, err := b.Submit(ctx, trace, Spec{"platform", "sample", Retry, priority})
		if err != nil && !errors.Is(err, ErrFull) {
			t.Fatal(err)
		}
	}
	count(t, b, "jobs", 3)
	for _, priority := range []int{Receipt, Heartbeat, Normal} {
		j, err := b.Claim(ctx, "holder", time.Minute)
		if err != nil || j.Priority != priority {
			t.Fatal(j, err)
		}
		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() {
				err := b.Finish(ctx, j, exec("INSERT INTO effects VALUES('once')"))
				if err != nil && !errors.Is(err, ErrLease) {
					t.Error(err)
				}
			})
		}
		wg.Wait()
	}
	count(t, b, "effects", 3)
	if _, err := b.Claim(ctx, "holder", time.Minute); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
}

package work

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"
)

func TestSpaceStopIsDurableAndFencesOnlyOriginalLease(t *testing.T) {
	b, open := fresh(t)
	ctx := t.Context()
	now := b.Now()
	setup := func() {
		b.Gate = func(context.Context, *sql.Tx, string) error { return nil }
		b.Now = func() time.Time { return now }
	}
	setup()
	west := trace
	west.Space = "west"
	spec := Spec{"platform", "step", Retry, Normal}
	lease := func() Job {
		if _, err := b.Submit(ctx, trace, spec); err != nil {
			t.Fatal(err)
		}
		j, err := b.Claim(ctx, "worker", time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		if err = b.Admit(ctx, j, exec("INSERT INTO effects VALUES('admitted')")); err != nil {
			t.Fatal(err)
		}
		return j
	}
	settle, lost, old := lease(), lease(), lease()
	if _, err := b.Submit(ctx, trace, spec); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Submit(ctx, trace, Spec{"platform", "device", Query, Normal}); err != nil {
		t.Fatal(err)
	}
	if err := b.Change(ctx, trace, "save", exec("SELECT 1"), event); err != nil {
		t.Fatal(err)
	}
	transition := func(state string) error {
		return b.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error { return b.SetSpaceState(ctx, tx, trace.Space, state) })
	}
	if err := transition(SpaceDraining); err != nil {
		t.Fatal(err)
	}
	if err := transition(SpaceArchived); !errors.Is(err, ErrReview) {
		t.Fatal(err)
	}
	if err := b.DB.Close(); err != nil {
		t.Fatal(err)
	}
	b = open()
	setup()
	if _, err := b.Submit(ctx, trace, spec); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("reopened stopped admission: %v", err)
	}
	if err := b.Change(ctx, trace, "update", exec("INSERT INTO effects VALUES('blocked')")); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	if err := b.Admit(ctx, settle, exec("INSERT INTO effects VALUES('blocked')")); !errors.Is(err, ErrLease) {
		t.Fatal(err)
	}
	if err := b.Renew(ctx, settle, time.Minute); !errors.Is(err, ErrLease) {
		t.Fatal(err)
	}
	for _, field := range []string{"space", "actor", "subject"} {
		forged := settle
		switch field {
		case "space":
			forged.Space = west.Space
		case "actor":
			forged.Actor = "other"
		case "subject":
			forged.Subject = "other"
		}
		if err := b.Finish(ctx, forged, nil); !errors.Is(err, ErrLease) {
			t.Errorf("%s %v", field, err)
		}
	}
	if err := b.Finish(ctx, settle, exec("INSERT INTO effects VALUES('settled')")); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Submit(ctx, west, spec); err != nil {
		t.Fatal(err)
	}
	j, err := b.Claim(ctx, "worker", time.Minute)
	if err != nil || j.Space != west.Space {
		t.Fatalf("%+v %v", j, err)
	}
	if err := b.Finish(ctx, j, nil); err != nil {
		t.Fatal(err)
	}
	e := event
	e.ID = "west_event"
	if err := b.Change(ctx, west, "update", exec("SELECT 1"), e); err != nil {
		t.Fatal(err)
	}
	if ok, err := b.Deliver(ctx, e.Module, e.Consumer, func(_ context.Context, _ *sql.Tx, m Message) error {
		if m.Space != west.Space {
			t.Fatal(m)
		}
		return nil
	}); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if err := transition(SpaceActive); err != nil {
		t.Fatal(err)
	}
	if err := b.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error { return b.CheckLease(ctx, tx, old) }); !errors.Is(err, ErrLease) {
		t.Fatal(err)
	}
	if err := b.Fail(ctx, old); err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Minute)
	if _, err := b.Claim(ctx, "worker", time.Minute); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("replayed %v", err)
	}
	if err := b.Finish(ctx, lost, nil); !errors.Is(err, ErrLease) {
		t.Fatal(err)
	}
	count(t, b, "effects", 4)
	count(t, b, "jobs WHERE state='failed' AND attempts=0 AND stopped=1", 1)
	count(t, b, "jobs WHERE state='review'", 2)
	count(t, b, "jobs WHERE state='verify'", 1)
	count(t, b, "outbox WHERE state='review'", 1)
	if err := transition(SpaceDraining); err != nil {
		t.Fatal(err)
	}
	report, err := b.Report(ctx)
	if err != nil || len(report.Pending) != 4 {
		t.Fatal(report, err)
	}
	for _, p := range report.Pending {
		if err := b.Reconcile(ctx, p, false); err != nil {
			t.Fatal(err)
		}
	}
	if err := transition(SpaceArchived); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Submit(ctx, trace, spec); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	if err := transition(SpaceActive); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Submit(ctx, trace, spec); err != nil {
		t.Fatal(err)
	}
}

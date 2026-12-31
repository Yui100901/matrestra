package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"
)

func TestWriterPlans(t *testing.T) {
	dir, k := t.TempDir(), key()
	db := database(t, dir, k)
	const update = "UPDATE hot SET n=n+? WHERE id=?"
	const read = "SELECT n FROM hot WHERE id=?"
	ctx := t.Context()
	failure := errors.New("abort")
	if err := db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "CREATE TABLE hot(id INTEGER PRIMARY KEY,n INTEGER); INSERT INTO hot VALUES(1,1),(2,2)")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	change := func(db *DB, id, delta, want int, abort bool) error {
		t.Helper()
		return db.WriteRepeated(ctx, func(ctx context.Context, tx *sql.Tx) error {
			q := Repeated(tx)
			child, cancel := context.WithCancel(ctx)
			cancel()
			if _, err := q.ExecContext(child, update, 500, id); !errors.Is(err, context.Canceled) {
				t.Fatalf("canceled update: %v", err)
			}
			if _, err := q.ExecContext(ctx, update, delta, id); err != nil {
				return err
			}
			var v int
			if err := q.QueryRowContext(ctx, read, id).Scan(&v); err != nil {
				return err
			}
			if v != want {
				t.Fatalf("id=%d, got %d want %d", id, v, want)
			}
			if abort {
				return failure
			}
			return nil
		})
	}
	if err := change(db, 1, 9, 10, true); !errors.Is(err, failure) || db.plans.count != 0 {
		t.Fatal("warm after rollback", err)
	}
	if err := change(db, 1, 1, 2, false); err != nil {
		t.Fatal(err)
	}
	initial, ok := db.plans.items.Load(update)
	if !ok {
		t.Fatal("missing prepared update")
	}
	if err := change(db, 2, 3, 5, true); !errors.Is(err, failure) {
		t.Fatal(err)
	}
	if err := change(db, 2, 5, 7, false); err != nil {
		t.Fatal(err)
	}
	after, _ := db.plans.items.Load(update)
	if initial != after || db.plans.count != 2 {
		t.Fatal("writer did not reuse the two templates")
	}
	// Execute an ordinary write in between service calls. Neither cached
	// results nor a transaction-local copy may hide the updated value.
	if err := db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "UPDATE hot SET n=98 WHERE id=1")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := change(db, 1, 1, 99, false); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if db.plans.count != 0 {
		t.Fatal("leaked plans")
	}
	reopened := database(t, dir, k)
	if err := change(reopened, 1, 1, 100, false); err != nil {
		t.Fatal(err)
	}
	if fresh, _ := reopened.plans.items.Load(update); fresh == initial {
		t.Fatal("old connection reused")
	}
}

func TestWriterPlanBoundAndContention(t *testing.T) {
	db := database(t, t.TempDir(), key())
	run := func(i int) error {
		return db.WriteRepeated(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
			var n int
			// Only the test varies the SQL, to exceed the per-database limit.
			if err := Repeated(tx).QueryRowContext(ctx, fmt.Sprintf("SELECT %d", i)).Scan(&n); err != nil {
				return err
			}
			if n != i {
				return errors.New("incorrect query")
			}
			return nil
		})
	}
	db.plans.mu.Lock()
	err := run(0)
	db.plans.mu.Unlock()
	if err != nil || db.plans.count != 0 {
		t.Fatal("cache contention changed committed outcome", err)
	}
	for i := range maxWriterPlans + 4 {
		if err := run(i); err != nil {
			t.Fatal(err)
		}
	}
	if db.plans.count != maxWriterPlans {
		t.Fatal("plans", db.plans.count)
	}
	// A full set of plans must not interfere with concurrent writers,
	// even with new templates or a different transaction's arguments.
	done := make(chan error, 12)
	for i := range cap(done) {
		go func() { done <- run(i * 4) }()
	}
	for range cap(done) {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if db.plans.count != maxWriterPlans {
		t.Fatal("bound exceeded")
	}
}

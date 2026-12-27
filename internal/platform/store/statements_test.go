package store

import (
	"context"
	"database/sql"
	"errors"
	"testing"
)

func TestRepeatedStatementsStayOnWriter(t *testing.T) {
	db := database(t, t.TempDir(), key())
	const upsert = "INSERT INTO sample(id,v) VALUES(1,?) ON CONFLICT(id) DO UPDATE SET v=excluded.v"
	const selectOne = "SELECT v FROM sample WHERE id=?"
	var old context.Context
	var oldTx *sql.Tx
	check := func(ctx context.Context, tx *sql.Tx, want int) error {
		var v int
		if err := Repeated(tx).QueryRowContext(ctx, selectOne, 1).Scan(&v); err != nil {
			return err
		}
		if v != want {
			t.Fatalf("stale value: got %d want %d", v, want)
		}
		return nil
	}
	err := db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "CREATE TABLE sample(id INTEGER PRIMARY KEY,v INTEGER)"); err != nil {
			return err
		}
		oldTx = tx
		ctx = WithStatements(ctx, tx)
		old = context.WithoutCancel(ctx)
		for i := 1; i <= 4; i++ {
			if _, err := Repeated(tx).ExecContext(ctx, upsert, i); err != nil {
				return err
			}
			if err := check(WithStatements(ctx, tx), tx, i); err != nil {
				return err
			}
		}
		if _, err := Repeated(tx).ExecContext(ctx, "INSERT INTO missing VALUES(1)"); err == nil {
			t.Fatal("prepare error lost on write")
		}
		var v int
		if err := Repeated(tx).QueryRowContext(ctx, "SELECT v FROM missing").Scan(&v); err == nil {
			t.Fatal("prepare error lost on read")
		}
		if err := Repeated(tx).QueryRowContext(ctx, selectOne, 2).Scan(&v); !errors.Is(err, sql.ErrNoRows) {
			t.Fatal("missing row", err)
		}
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		if _, err := Repeated(tx).ExecContext(canceled, upsert, 99); !errors.Is(err, context.Canceled) {
			t.Fatal("canceled reuse", err)
		}
		if n := len(ctx.Value(statementsKey{}).(*statements).byQuery); n != 2 {
			t.Fatal("expected two prepared statements", n)
		}
		return check(ctx, tx, 4)
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := check(old, oldTx, 4); err == nil {
		t.Fatal("reused committed writer")
	}
	rollback := errors.New("cancel change")
	err = db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		if _, err := Repeated(tx).ExecContext(old, upsert, 5); err != nil {
			return err
		}
		if err := check(old, tx, 5); err != nil {
			return err
		}
		if err := check(WithStatements(old, tx), tx, 5); err != nil {
			return err
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
	if err := db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error { return check(ctx, tx, 4) }); err != nil {
		t.Fatal(err)
	}
}

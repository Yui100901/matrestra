package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Yui100901/matrestra/internal/platform/module"
	"github.com/Yui100901/matrestra/internal/platform/store/dbgen"
)

func key() []byte { b := make([]byte, 32); rand.Read(b); return b }

func database(t *testing.T, dir string, k []byte) *DB {
	t.Helper()
	db, err := Open(t.Context(), dir, k)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func schema(id string, deps []string, ddls ...string) Schema {
	files := fstest.MapFS{}
	for i, ddl := range ddls {
		files[fmt.Sprintf("migrations/%03d_schema.sql", i+1)] = &fstest.MapFile{Data: []byte(ddl)}
	}
	return Schema{Definition: module.Definition{ID: id, Requires: deps, Tables: []string{id}}, Files: files}
}

func TestUpgrade(t *testing.T) {
	ctx := t.Context()
	dir, k := t.TempDir(), key()
	db := database(t, dir, k)
	const ddl = "CREATE TABLE base (id INTEGER PRIMARY KEY)"
	a := schema("base", nil, ddl)
	b := schema("extra", []string{"base"}, "CREATE TABLE extra (p INTEGER REFERENCES base(id))")
	if err := db.Migrate(ctx, []Schema{a}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.reader.Exec("SELECT * FROM extra"); err == nil {
		t.Fatal("uninstalled table")
	}
	if _, err := Open(ctx, dir, k); !errors.Is(err, ErrInUse) {
		t.Fatalf("duplicate writer: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(ctx, dir, key()); !errors.Is(err, ErrKey) {
		t.Fatalf("key: %v", err)
	}
	db = database(t, dir, k)
	for range 2 {
		if err := db.Migrate(ctx, []Schema{b, a}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Migrate(ctx, []Schema{a}); !errors.Is(err, ErrMigration) {
		t.Fatal("lost installed module", err)
	}
	broken := schema("base", nil, ddl, "CREATE TABLE incomplete (n INTEGER); INSERT INTO missing VALUES (1)")
	if err := db.Migrate(ctx, []Schema{broken, b}); err == nil {
		t.Fatal("broken migration succeeded")
	}
	if _, err := db.reader.Exec("SELECT * FROM incomplete"); err == nil {
		t.Fatal("DDL was not rolled back")
	}
	ledger, err := dbgen.New(db.reader).Ledger(ctx)
	if err != nil || len(ledger) != 2 || ledger[1].Dependencies != "base" {
		t.Fatal(ledger, err)
	}
	upgraded := schema("base", nil, ddl, "ALTER TABLE base ADD COLUMN version INTEGER NOT NULL DEFAULT 1")
	if err := db.Migrate(ctx, []Schema{b, upgraded}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.reader.Exec("SELECT version FROM base"); err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(ctx, []Schema{b, schema("base", nil, ddl+" ", "SELECT 1")}); !errors.Is(err, ErrMigration) {
		t.Fatal("checksum", err)
	}
	if _, err := db.writer.Exec("DELETE FROM goose_base WHERE version_id=1"); err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(ctx, []Schema{b, upgraded}); !errors.Is(err, ErrMigration) {
		t.Fatal("history gap", err)
	}
}

func TestPragmasAndAtomicity(t *testing.T) {
	db := database(t, t.TempDir(), key())
	ctx := t.Context()
	if s := db.Stats(); s.Reads.MaxOpenConnections != MaxReaders || s.Writes.MaxOpenConnections != 1 {
		t.Fatal(s)
	}
	for _, pool := range []*sql.DB{db.writer, db.reader} {
		var held []*sql.Conn
		for i := 0; i < pool.Stats().MaxOpenConnections; i++ {
			conn, err := pool.Conn(ctx)
			if err != nil {
				t.Fatal(err)
			}
			held = append(held, conn)
			for name, want := range map[string]string{"journal_mode": "wal", "synchronous": "2", "foreign_keys": "1", "busy_timeout": "750"} {
				var got string
				if err := conn.QueryRowContext(ctx, "PRAGMA "+name).Scan(&got); err != nil || got != want {
					t.Fatalf("%s=%s: %v", name, got, err)
				}
			}
		}
		for _, conn := range held {
			if err := conn.Close(); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := db.reader.Exec("DELETE FROM platform_instance"); err == nil {
		t.Fatal("read pool writable")
	}
	if _, err := db.writer.Exec("CREATE TABLE parent (id INTEGER PRIMARY KEY); CREATE TABLE child(p INTEGER REFERENCES parent(id))"); err != nil {
		t.Fatal(err)
	}
	err := db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO parent VALUES(1)"); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO child VALUES(2)")
		return err
	})
	if err == nil {
		t.Fatal("missing FK error")
	}
	var n int
	if err := db.reader.QueryRow("SELECT count(*) FROM parent").Scan(&n); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	tx, err := db.writer.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err = tx.Exec("INSERT INTO parent VALUES(2)"); err != nil {
		t.Fatal(err)
	}
	if err := db.reader.QueryRow("SELECT count(*) FROM parent").Scan(&n); err != nil || n != 0 {
		t.Fatal("dirty read", n, err)
	}
	deadline, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	err = db.Write(deadline, func(context.Context, *sql.Tx) error { t.Fatal("ran expired write"); return nil })
	if !errors.Is(err, context.DeadlineExceeded) || db.Stats().FailedWrites != 2 || db.Stats().Writes.WaitCount < 1 {
		t.Fatal(err, db.Stats())
	}
}

func TestConcurrentReadWrite(t *testing.T) {
	db := database(t, t.TempDir(), key())
	if _, err := db.writer.Exec("CREATE TABLE counters(n INTEGER); INSERT INTO counters VALUES(0)"); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 24 {
		wg.Go(func() {
			err := db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
				_, err := tx.ExecContext(ctx, "UPDATE counters SET n=n+1")
				return err
			})
			if err != nil {
				t.Error(err)
			}
		})
		wg.Go(func() {
			var v int
			if err := db.reader.QueryRow("SELECT n FROM counters").Scan(&v); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	var n int
	if err := db.reader.QueryRow("SELECT n FROM counters").Scan(&n); err != nil || n != 24 {
		t.Fatal(n, err)
	}
}

func TestRefuseTruncatedDB(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, DatabaseFile), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(t.Context(), dir, key()); !errors.Is(err, ErrIntegrity) {
		t.Fatal(err)
	}
}

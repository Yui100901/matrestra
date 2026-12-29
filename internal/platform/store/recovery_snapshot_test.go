package store

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// Only the child test binary exits abruptly. It owns a new directory under
// t.TempDir and receives a random test key through stdin, not the environment.
func TestRecoverySnapshotWALAndPageLimit(t *testing.T) {
	ctx := t.Context()
	const child = "matrestra-wal-child"
	const interrupted = 42
	const ddl = "CREATE TABLE records(id INTEGER PRIMARY KEY, state TEXT, payload BLOB)"
	schemas := []Schema{schema("records", nil, ddl)}
	if os.Args[len(os.Args)-1] == child {
		k := make([]byte, 32)
		if _, err := io.ReadFull(os.Stdin, k); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir("live", 0700); err != nil {
			t.Fatal(err)
		}
		db := database(t, "live", k)
		if err := db.Migrate(ctx, schemas); err != nil {
			t.Fatal(err)
		}
		for _, stmt := range []string{"PRAGMA wal_autocheckpoint=0", "PRAGMA wal_checkpoint(TRUNCATE)",
			"INSERT INTO records VALUES(1,'committed',zeroblob(524288))"} {
			if _, err := db.writer.ExecContext(ctx, stmt); err != nil {
				t.Fatal(err)
			}
		}
		err := db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
			if _, err := tx.ExecContext(ctx, "UPDATE records SET state='uncommitted'"); err != nil {
				return err
			}
			os.Exit(interrupted)
			return nil
		})
		t.Fatal("expected abrupt exit", err)
	}
	root, k := t.TempDir(), key()
	dir := filepath.Join(root, "live")
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestRecoverySnapshotWALAndPageLimit$", "--", child)
	cmd.Dir, cmd.Stdin = root, bytes.NewReader(k)
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != interrupted {
		t.Fatalf("fixture exit %v: %s", err, out)
	}
	wal, err := os.Stat(filepath.Join(dir, DatabaseFile+"-wal"))
	if err != nil || wal.Size() <= 512<<10 {
		t.Fatal("missing uncheckpointed WAL", err)
	}
	started := time.Now()
	db := database(t, dir, k)
	check := func(db *DB, frozen bool) {
		t.Helper()
		var state string
		var size, n int
		if err := db.Read().QueryRowContext(ctx, "SELECT state,length(payload),(SELECT count(*) FROM records) FROM records WHERE id=1").Scan(&state, &size, &n); err != nil || state != "committed" || size != 512<<10 || n != 1 {
			t.Fatal("partial transaction", state, size, n, err)
		}
		if got, err := db.Frozen(ctx); err != nil || got != frozen {
			t.Fatal("unexpected isolation state", got, err)
		}
	}
	check(db, false)
	t.Logf("reopened %d-byte WAL in %s", wal.Size(), time.Since(started))
	snapshot := filepath.Join(root, "snapshot")
	settings := Settings{Listen: "127.0.0.1:7331"}
	if err := db.Backup(ctx, snapshot, k, schemas, settings); err != nil {
		t.Fatal(err)
	}

	// Limit only this connection's page count. Do not fill the system disk.
	var pages, limit int
	if err := db.writer.QueryRowContext(ctx, "PRAGMA page_count").Scan(&pages); err != nil {
		t.Fatal(err)
	}
	if err := db.writer.QueryRowContext(ctx, fmt.Sprintf("PRAGMA max_page_count=%d", pages)).Scan(&limit); err != nil || limit != pages {
		t.Fatal("page cap", err)
	}
	failed := db.Stats().FailedWrites
	err = db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "UPDATE records SET state='changed' WHERE id=1"); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO records VALUES(2,'overflow',zeroblob(1048576))")
		return err
	})
	var full *sqlite.Error
	if !errors.As(err, &full) || full.Code()&255 != sqlite3.SQLITE_FULL || db.Stats().FailedWrites != failed+1 {
		t.Fatal("database limit not observed", err)
	}
	check(db, false)
	if err := db.Check(ctx); err != nil {
		t.Fatal(err)
	}
	if err := Verify(ctx, snapshot, k, schemas); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(root, "recovered")
	incompatible := []Schema{schema("records", nil, ddl, "ALTER TABLE records ADD COLUMN value TEXT")}
	if err := Restore(ctx, snapshot, dest, k, incompatible); !errors.Is(err, ErrMigration) {
		t.Fatal("different version accepted", err)
	}
	if _, err := os.Stat(dest); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("partial destination", err)
	}
	if err := Restore(ctx, snapshot, dir, k, schemas); err == nil {
		t.Fatal("overwrote source")
	}
	check(db, false)
	if err := Restore(ctx, snapshot, dest, k, schemas); err != nil {
		t.Fatal(err)
	}
	restored := database(t, dest, k)
	check(restored, true)
	data, err := os.ReadFile(filepath.Join(dest, configuration))
	var recovered Settings
	if err != nil || json.Unmarshal(data, &recovered) != nil || settings != recovered {
		t.Fatal("settings mismatch", err)
	}
}

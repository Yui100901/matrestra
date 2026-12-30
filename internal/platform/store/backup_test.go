package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSnapshotManifestSize(t *testing.T) {
	dir, k := t.TempDir(), key()
	// Pad one string to test the serialized byte boundary without creating
	// thousands of files. The existing reader must accept any published size.
	m := manifest{Format: 1, Modules: []string{"样例"}, Digests: map[string]string{
		DatabaseFile: strings.Repeat("a", 64), configuration: strings.Repeat("b", 64),
	}}
	small, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	m.Modules[0] += strings.Repeat("x", manifestLimit-len(small))
	save := func(name string) error {
		return stage(filepath.Join(dir, name), func(tmp string) error {
			return writeManifest(tmp, k, m)
		})
	}
	if err := save("exact"); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "exact", metadata)
	if st, err := os.Stat(file); err != nil || st.Size() != manifestLimit {
		t.Fatal("wrong fixture size", err)
	}
	if _, err := inspect(filepath.Join(dir, "exact"), k); err != nil {
		t.Fatal(err)
	}
	m.Modules[0] += "x"
	if err := save("over"); !errors.Is(err, ErrSnapshot) {
		t.Fatal("writer did not reject oversized manifest", err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 || entries[0].Name() != "exact" {
		t.Fatal("incomplete snapshot published or staging directory left behind", err)
	}
}

func TestBackupVerifyRestore(t *testing.T) {
	dir := t.TempDir()
	ctx := t.Context()
	k := key()
	db := database(t, filepath.Join(dir, "live"), k)
	schemas := []Schema{schema("records", nil, "CREATE TABLE records(space TEXT,id TEXT, PRIMARY KEY(space,id))")}
	if err := db.Migrate(ctx, schemas); err != nil {
		t.Fatal(err)
	}
	if _, err := db.writer.Exec("INSERT INTO records VALUES ('east','before')"); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(db.dir, "files", "e"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(db.dir, "files", "e", "artifact"), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	snapshot := filepath.Join(dir, "backup")
	restored := filepath.Join(dir, "restored")
	settings := Settings{Listen: "127.0.0.1:7331"}
	if err := db.Backup(ctx, filepath.Join(db.dir, "files", "nested"), k, schemas, settings); err == nil {
		t.Fatal("recursive backup")
	}
	if err := db.Backup(ctx, snapshot, k, schemas, settings); err != nil {
		t.Fatal(err)
	}
	if err := db.Backup(ctx, snapshot, k, schemas, settings); err == nil {
		t.Fatal("overwrote snapshot")
	}
	if _, err := db.writer.Exec("UPDATE records SET id='after'"); err != nil {
		t.Fatal(err)
	}
	if err := Verify(ctx, snapshot, k, schemas); err != nil {
		t.Fatal(err)
	}
	if err := Restore(ctx, snapshot, restored, key(), schemas); !errors.Is(err, ErrKey) {
		t.Fatal(err)
	}
	if err := Restore(ctx, snapshot, restored, k, nil); !errors.Is(err, ErrMigration) {
		t.Fatal(err)
	}
	if err := Restore(ctx, snapshot, restored, k, schemas); err != nil {
		t.Fatal(err)
	}
	if err := Restore(ctx, snapshot, restored, k, schemas); err == nil {
		t.Fatal("target overwritten")
	}
	fresh := database(t, restored, k)
	if frozen, err := fresh.Frozen(ctx); !frozen || err != nil {
		t.Fatal(frozen, err)
	}
	var id string
	if err := fresh.reader.QueryRow("SELECT id FROM records WHERE space='east'").Scan(&id); err != nil || id != "before" {
		t.Fatal(id, err)
	}
	if b, err := os.ReadFile(filepath.Join(restored, "files", "e", "artifact")); err != nil || string(b) != "fixture" {
		t.Fatal(err)
	}
	for _, name := range []string{configuration, DatabaseFile, "files/e/artifact", metadata} {
		file := filepath.Join(snapshot, name)
		original, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte("damaged"), 0600); err != nil {
			t.Fatal(err)
		}
		invalid := filepath.Join(dir, "invalid")
		if err := Restore(ctx, snapshot, invalid, k, schemas); err == nil {
			t.Fatal("tamper accepted", name)
		}
		if _, err := os.Stat(invalid); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("partial destination")
		}
		if err := os.WriteFile(file, original, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Remove(filepath.Join(snapshot, "files", "e", "artifact")); err != nil {
		t.Fatal(err)
	}
	if err := Verify(ctx, snapshot, k, schemas); !errors.Is(err, ErrSnapshot) {
		t.Fatal(err)
	}
}

func TestNoLinkedFiles(t *testing.T) {
	dir := t.TempDir()
	k := key()
	db := database(t, filepath.Join(dir, "live"), k)
	if err := os.Symlink(dir, filepath.Join(db.dir, "files")); err != nil {
		t.Skip("symbolic links unavailable")
	}
	if err := db.Backup(t.Context(), filepath.Join(dir, "snapshot"), k, nil, Settings{}); err == nil {
		t.Fatal("allowed symlink")
	}
}

func TestSQLiteBusy(t *testing.T) {
	ctx := t.Context()
	db := database(t, t.TempDir(), key())
	peer, err := sql.Open("sqlite", dsn(filepath.Join(db.dir, DatabaseFile), false))
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	tx, err := peer.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	start := time.Now()
	err = db.Write(ctx, func(context.Context, *sql.Tx) error { t.Fatal("ran callback while externally locked"); return nil })
	if err == nil || time.Since(start) < 400*time.Millisecond || db.Stats().FailedWrites == 0 {
		t.Fatal("lock not observed", err)
	}
}

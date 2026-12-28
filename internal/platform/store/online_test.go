package store

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestOnlineCapture(t *testing.T) {
	ctx := t.Context()
	dir, k := t.TempDir(), key()
	db := database(t, filepath.Join(dir, "live"), k)
	schemas := []Schema{schema("documents", nil, "CREATE TABLE documents (id TEXT PRIMARY KEY)")}
	if err := db.Migrate(ctx, schemas); err != nil {
		t.Fatal(err)
	}
	if _, err := db.writer.Exec("INSERT INTO documents VALUES ('committed')"); err != nil {
		t.Fatal(err)
	}
	secret := []byte("unrelated-password-file")
	if err := os.WriteFile(filepath.Join(db.dir, "initial-root-password.txt"), secret, 0600); err != nil {
		t.Fatal(err)
	}
	publish := func(name string, data []byte) {
		t.Helper()
		if err := db.PublishFile("example", name, func(f *os.File) error { _, err := f.Write(data); return err }); err != nil {
			t.Fatal(err)
		}
	}
	publish("committed", []byte("part of snapshot"))
	publish("orphan", secret)
	b := InstanceBackups{DB: db, Schemas: schemas}
	b.Sources = []SnapshotSource{func(ctx context.Context, snapshot *sql.DB, add SnapshotCopy) error {
		if _, err := db.writer.ExecContext(ctx, "INSERT INTO documents VALUES ('during-copy')"); err != nil {
			return err
		}
		if _, err := snapshot.ExecContext(ctx, "DELETE FROM documents"); err == nil {
			t.Fatal("writable snapshot")
		}
		var id string
		if err := snapshot.QueryRowContext(ctx, "SELECT id FROM documents").Scan(&id); err != nil {
			return err
		}
		return add("example", id, func(f *os.File) error {
			data, err := io.ReadAll(f)
			if err != nil || !bytes.Equal(data, []byte("part of snapshot")) {
				return ErrSnapshot
			}
			return nil
		})
	}}
	id := NewBackupID()
	row, err := b.Create(ctx, id, k)
	if err != nil {
		t.Fatal(err)
	}
	list, skipped, err := b.List(ctx, k)
	if err != nil || skipped != 0 || len(list) != 1 || list[0] != row || row.Files != 3 || row.Modules != 1 || row.Instance == "" {
		t.Fatal(list, err)
	}
	if _, err := b.Create(ctx, id, k); err == nil {
		t.Fatal("overwritten")
	}
	if _, err := b.Create(ctx, "../other", k); err == nil {
		t.Fatal("unsafe identifier")
	}
	if _, _, err := b.List(ctx, key()); !errors.Is(err, ErrKey) {
		t.Fatal(err)
	}
	if frozen, err := db.Frozen(ctx); err != nil || frozen {
		t.Fatal("live database changed", err)
	}
	src := filepath.Join(db.dir, backupDirectory, id)
	if _, err := os.Lstat(filepath.Join(src, "files", "example", "orphan")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("uncommitted file")
	}
	if err := Verify(ctx, src, k, schemas); err != nil {
		t.Fatal(err)
	}
	archive, err := b.Export(ctx, id, k)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	target := filepath.Join(dir, "unpacked")
	extractArchive(t, archive, target, secret, k)
	if err := Verify(ctx, target, k, schemas); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(dir, "isolated")
	if err := Restore(ctx, target, dest, k, schemas); err != nil {
		t.Fatal(err)
	}
	recovered := database(t, dest, k)
	if frozen, err := recovered.Frozen(ctx); err != nil || !frozen {
		t.Fatal("restore not isolated", err)
	}
	_, verified, err := b.verified(ctx, id, k)
	if err != nil {
		t.Fatal(err)
	}
	var count int
	if err := recovered.Read().QueryRow("SELECT COUNT(*) FROM documents").Scan(&count); err != nil || count != 1 {
		t.Fatal("inconsistent database", count, err)
	}
	if err := os.WriteFile(filepath.Join(src, "files", "example", "committed"), secret, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Verify(ctx, id, k); err == nil {
		t.Fatal("corruption undetected")
	}
	if err := writeArchive(ctx, src, tar.NewWriter(io.Discard), verified, k); !errors.Is(err, ErrSnapshot) {
		t.Fatal("packaged a member changed after verification", err)
	}
	if _, err := b.Export(ctx, id, k); err == nil {
		t.Fatal("released corrupted archive")
	}
	if err := os.WriteFile(filepath.Join(src, metadata), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if list, skipped, err := b.List(ctx, k); err != nil || skipped != 1 || len(list) != 0 {
		t.Fatal("unsigned record", list, skipped, err)
	}
}

func extractArchive(t *testing.T, archive *BackupArchive, target string, secret, key []byte) {
	t.Helper()
	data, err := io.ReadAll(archive)
	if err != nil || int64(len(data)) != archive.Size {
		t.Fatal("wrong archive length", err)
	}
	z, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	tr := tar.NewReader(z)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		switch h.Name {
		case DatabaseFile, metadata, signature, configuration, "files/example/committed":
		default:
			t.Fatalf("unexpected member %q", h.Name)
		}
		content, err := io.ReadAll(tr)
		if err != nil || bytes.Contains(content, secret) || bytes.Contains(content, key) || h.Typeflag != tar.TypeReg || h.Mode != 0600 {
			t.Fatal("unsafe archive", h.Name, err)
		}
		name := filepath.Join(target, filepath.FromSlash(h.Name))
		if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
			t.Fatal(err)
		}
		if err := writeFile(name, content); err != nil {
			t.Fatal(err)
		}
	}
}

func TestOnlineMissingOrUnverifiedFiles(t *testing.T) {
	ctx, dir, k := t.Context(), t.TempDir(), key()
	db := database(t, filepath.Join(dir, "live"), k)
	b := InstanceBackups{DB: db}
	b.Sources = []SnapshotSource{func(ctx context.Context, snapshot *sql.DB, add SnapshotCopy) error {
		return add("example", "removed", func(f *os.File) error { return ErrIntegrity })
	}}
	id := NewBackupID()
	if _, err := b.Create(ctx, id, k); err == nil {
		t.Fatal("missing member published")
	}
	if _, err := os.Lstat(filepath.Join(db.dir, "files")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("changed live file tree", err)
	}
	if err := db.PublishFile("example", "removed", func(f *os.File) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Create(ctx, id, k); err == nil {
		t.Fatal("invalid member published")
	}
	if entries, err := os.ReadDir(filepath.Join(db.dir, backupDirectory)); err != nil || len(entries) != 0 {
		t.Fatal("partial files", entries, err)
	}
	b.Sources = nil
	b.WebDir = dir
	if _, err := b.Create(ctx, id, k); err == nil {
		t.Fatal("published under web root")
	}
	b.WebDir = filepath.Join(db.dir, backupDirectory)
	if _, err := b.Create(ctx, id, k); err == nil {
		t.Fatal("published in web root")
	}
}

func TestOnlineInstanceIsolation(t *testing.T) {
	ctx, dir, k := t.Context(), t.TempDir(), key()
	first := InstanceBackups{DB: database(t, filepath.Join(dir, "first"), k)}
	other := InstanceBackups{DB: database(t, filepath.Join(dir, "other"), k)}
	id := NewBackupID()
	if _, err := first.Create(ctx, id, k); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(first.DB.dir, backupDirectory, id)
	target, err := other.directory(true)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(filepath.Join(target, id), os.DirFS(src)); err != nil {
		t.Fatal(err)
	}
	if records, skipped, err := other.List(ctx, k); err != nil || skipped != 1 || len(records) != 0 {
		t.Fatal("trusted another instance", records, skipped, err)
	}
	if _, err := other.Export(ctx, id, k); err == nil {
		t.Fatal("exported another instance")
	}
	if _, err := other.Verify(ctx, id, k); err == nil {
		t.Fatal("verified another instance")
	}
}

package executor

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Yui100901/matrestra/internal/modules/ops/wire"
)

func TestRestoreOnlyUnmodifiedWrite(t *testing.T) {
	root := workspace(t)
	name := filepath.Join(root, "config")
	backup := filepath.Join(root, backupName("config"))
	write := func(path, content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	expect := func(content string) {
		t.Helper()
		if got, err := os.ReadFile(name); err != nil || string(got) != content {
			t.Fatalf("wanted %q, got %q (%v)", content, got, err)
		}
	}
	req := wire.Request{Kind: "write", Root: root, Path: "config", Content: "first", Expected: "missing", BackupRun: "one"}
	req.ContentDigest = digest([]byte(req.Content))
	created := run(t, req, false)
	if !created.Backup || created.Status != "success" {
		t.Fatal(created)
	}
	if st, err := os.Stat(backup); err != nil || st.Mode().Perm() != 0600 {
		t.Fatal("insecure backup", err)
	}
	undo := wire.Request{Kind: "write", Root: root, Path: "config", Expected: created.After, Baseline: created.After, RestoreRun: "one", RestoreDigest: "missing"}
	if r := run(t, undo, false); r.Status != "success" || r.After != "missing" || r.Backup {
		t.Fatal(r)
	}
	if _, err := os.Stat(name); !os.IsNotExist(err) {
		t.Fatal("did not undo creation")
	}
	write(name, "original")
	req.Content, req.Expected, req.BackupRun = "replacement", digest([]byte("original")), "two"
	req.ContentDigest = digest([]byte(req.Content))
	updated := run(t, req, false)
	if !updated.Backup || updated.Before != req.Expected || updated.Status != "success" {
		t.Fatal(updated)
	}
	undo.Expected, undo.Baseline, undo.RestoreDigest = updated.After, updated.After, updated.Before
	undo.Check = true
	if r := run(t, undo, false); r.Status != "blocked" {
		t.Fatal("wrong run", r)
	}
	undo.RestoreRun = "two"
	if r := run(t, undo, false); r.Status != "success" || !r.Changed || r.Output != "" {
		t.Fatal("preview", r)
	}
	expect(req.Content)
	undo.Check = false
	write(name, "manual edit")
	if r := run(t, undo, false); r.Status != "blocked" {
		t.Fatal("later edit", r)
	}
	expect("manual edit")
	write(name, req.Content)
	previous, err := os.ReadFile(backup)
	if err != nil {
		t.Fatal(err)
	}
	write(backup, string(previous)+"corruption")
	if r := run(t, undo, false); r.Status != "blocked" {
		t.Fatal("tampered backup", r)
	}
	expect(req.Content)
	write(backup, string(previous))
	if r := run(t, undo, false); r.Status != "success" || r.After != req.Expected || r.Backup || r.Output != "" {
		t.Fatal(r)
	}
	expect("original")
	if r := run(t, undo, false); r.Status != "blocked" {
		t.Fatal("replayed restoration", r)
	}
}

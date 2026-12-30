//go:build delivery || containers || complete

package host

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/Yui100901/matrestra/internal/modules/delivery/blob"
	"github.com/Yui100901/matrestra/internal/platform/config"
	"github.com/Yui100901/matrestra/internal/platform/store"
)

// The files are lost on the original data volume, before backup starts.
// Manifest verification alone cannot detect such a missing or damaged stream.
func TestRecoverySnapshotDeliveryFiles(t *testing.T) {
	ctx := t.Context()
	t.Chdir(t.TempDir())
	c := config.Config{Data: "source", KeyFile: "drill.key"}
	if err := config.Keygen(c.KeyFile); err != nil {
		t.Fatal(err)
	}
	db, err := Open(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	source := blob.Key{Space: "east", ID: "shared"}
	artifact := blob.Key{Space: "east", ID: "shared", Artifact: true}
	put := func(k blob.Key, body string) []byte {
		t.Helper()
		ref, err := k.Put(ctx, db, func(w io.Writer) error { _, err := io.WriteString(w, body); return err })
		if err != nil {
			t.Fatal(err)
		}
		return ref
	}
	a, b := put(source, "source"), put(artifact, "artifact")
	if err := db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO delivery_locks VALUES('east','project','shared',1,X'00',X'00',?)", a); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO delivery_artifacts VALUES('east','project','shared','build',1,'digest',X'00',?)", b)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	const verified = "good"
	if err := Snapshot(ctx, "create", verified, c); err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(c.Data, "files", "*", "*.mxd"))
	if err != nil || len(files) != 2 {
		t.Fatal("expected two streams", err)
	}
	for i, kind := range []string{"missing", "damaged"} {
		t.Run(kind, func(t *testing.T) {
			f := files[i]
			body, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			if kind == "missing" {
				err = os.Remove(f)
			} else {
				bad := append([]byte(nil), body...)
				bad[len(bad)-1] ^= 1
				err = os.WriteFile(f, bad, 0600)
			}
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := os.WriteFile(f, body, 0600); err != nil {
					t.Error(err)
				}
			}()
			const snap = "new"
			if err := Snapshot(ctx, "create", snap, c); !errors.Is(err, store.ErrSnapshot) {
				t.Fatalf("create accepted %s stream: %v", kind, err)
			}
			if _, err := os.Stat(snap); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("published unusable snapshot")
			}
			legacy := kind + "-legacy"
			legacyInventory(t, c, legacy)
			if err := Snapshot(ctx, "verify", legacy, c); !errors.Is(err, store.ErrSnapshot) {
				t.Fatal("accepted inconsistent legacy backup", err)
			}
			dest := c
			dest.Data = kind + "-isolated"
			if err := Snapshot(ctx, "restore", legacy, dest); !errors.Is(err, store.ErrSnapshot) {
				t.Fatal("restored inconsistent legacy backup", err)
			}
			if _, err := os.Stat(dest.Data); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("partial restoration")
			}
			if err := Snapshot(ctx, "verify", verified, c); err != nil {
				t.Fatal("used damaged live tree to verify a good backup", err)
			}
		})
	}
	if err := Snapshot(ctx, "create", "new", c); err != nil {
		t.Fatal("failed to reuse the destination after repair", err)
	}
	c.Data = "restored"
	if err := Snapshot(ctx, "restore", verified, c); err != nil {
		t.Fatal(err)
	}
}

// Older offline copies inventoried the available files without checking
// their references. Preserve the real migration ledger and manifest format.
func legacyInventory(t *testing.T, c config.Config, path string) {
	t.Helper()
	key, err := c.Key()
	if err != nil {
		t.Fatal(err)
	}
	defer clear(key)
	schemas, err := Schemas()
	if err != nil {
		t.Fatal(err)
	}
	for i := range schemas {
		schemas[i].Snapshot = nil
	}
	db, err := store.Open(t.Context(), c.Data, key)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.Backup(t.Context(), path, key, schemas, store.Settings{}); err != nil {
		t.Fatal(err)
	}
}

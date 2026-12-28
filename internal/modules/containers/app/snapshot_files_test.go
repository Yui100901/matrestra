package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/Yui100901/matrestra/internal/platform/module"
	"github.com/Yui100901/matrestra/internal/platform/store"
)

func TestOnlineImageReferences(t *testing.T) {
	ctx := t.Context()
	root, k := t.TempDir(), make([]byte, 32)
	db, err := store.Open(ctx, filepath.Join(root, "live"), k)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	schemas := []store.Schema{{Definition: module.Definition{ID: "containers", Tables: []string{"containers_operations", "containers_packages", "containers_locks"}}, Files: os.DirFS("..")}}
	if err := db.Migrate(ctx, schemas); err != nil {
		t.Fatal(err)
	}
	s := imageService(t, db)
	img, o := testPackageImage(t, 64<<10)
	defer img.Close()
	o.State = "success"
	ref, err := s.sealImage(ctx, &o, img, img.Pin(o.Host.Platform))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(o)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO containers_operations VALUES(?,?,?,1,'success',1,'test',?)", o.Binding.Actor.Space, o.ProjectID, o.ID, raw); err != nil {
			return err
		}
		return storePackage(ctx, tx, o, ref)
	}); err != nil {
		t.Fatal(err)
	}
	backups := store.InstanceBackups{DB: db, Schemas: schemas, Sources: []store.SnapshotSource{s.SnapshotFiles}}
	item, err := backups.Create(ctx, store.NewBackupID(), k)
	if err != nil || item.Files != 3 {
		t.Fatal(item, err)
	}
	name := imageFile(o.Binding.Actor.Space, o.ProjectID, o.ID)
	if err := os.Truncate(filepath.Join(root, "live", "files", imageDirectory, name), 1); err != nil {
		t.Fatal(err)
	}
	if _, err := backups.Create(ctx, store.NewBackupID(), k); err == nil {
		t.Fatal("accepted corrupt image")
	}
	if _, err := backups.Verify(ctx, item.ID, k); err != nil {
		t.Fatal(err)
	}
}

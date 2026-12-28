package blob

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/Yui100901/matrestra/internal/platform/store"
)

func TestOnlineDeliveryReferences(t *testing.T) {
	db, dir, k := storage(t)
	ctx := t.Context()
	source, artifact := Key{"s", "same", false}, Key{"s", "same", true}
	a := put(t, db, source, []byte("source"))
	b := put(t, db, artifact, nil)
	put(t, db, Key{"s", "new", false}, []byte("uncommitted"))
	if err := db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `CREATE TABLE delivery_locks(space_id TEXT,id TEXT,content BLOB);
			CREATE TABLE delivery_artifacts(space_id TEXT,id TEXT,content BLOB)`); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO delivery_locks VALUES ('s','same',?),('s','legacy',?)", a, []byte("inline")); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO delivery_artifacts VALUES ('s','same',?)", b)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	backups := store.InstanceBackups{DB: db, Sources: []store.SnapshotSource{SnapshotFiles}}
	item, err := backups.Create(ctx, store.NewBackupID(), k)
	if err != nil || item.Files != 4 {
		t.Fatal(item, err)
	}
	if err := os.Truncate(filepath.Join(dir, "live", "files", directory, source.name()), 1); err != nil {
		t.Fatal(err)
	}
	if _, err := backups.Create(ctx, store.NewBackupID(), k); err == nil {
		t.Fatal("damaged source included")
	}
	if _, err := backups.Verify(ctx, item.ID, k); err != nil {
		t.Fatal(err)
	}
}

package host

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/store"
)

// An image committed through the normal service must be readable by the
// backup-only validator. No daemon, SSH connection or live service is needed
// for either recovery path.
func TestRecoverySnapshotImageFiles(t *testing.T) {
	h := newContainerLab(t, "test")
	ctx := t.Context()
	op, err := h.service.Preview(h.actor, api.ContainerPreview{Target: h.source, Kind: "export", Image: fixtureImage().Pin("linux/amd64").ID, Reason: "backup drill"})
	if err != nil {
		t.Fatal(err)
	}
	h.apply(t, op, h.actor, "execute")
	h.worker.Cycle(ctx)
	if done := h.get(t, op.ID); done.State != "success" || done.PackageID != op.ID {
		t.Fatal("export", done.State)
	}
	schemas := recoverySchemas(t, h.bundles)
	sources, err := h.db.SnapshotSources(ctx, h.key, schemas)
	if err != nil {
		t.Fatal(err)
	}
	b := store.InstanceBackups{DB: h.db, Schemas: schemas, Sources: sources}
	online, err := b.Create(ctx, store.NewBackupID(), h.key)
	if err != nil {
		t.Fatal(err)
	}
	restore := recoverySnapshot(t, h.lab)

	root, err := h.db.Files("containers-v1")
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	names, err := fs.Glob(root.FS(), "*.mxc")
	if err != nil || len(names) != 1 {
		t.Fatal("missing exported image", err)
	}
	f, err := root.OpenFile(names[0], os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	target := filepath.Join(t.TempDir(), "incomplete")
	if err := h.db.Backup(ctx, target, h.key, schemas, store.Settings{}); !errors.Is(err, store.ErrSnapshot) {
		t.Fatal("damaged image", err)
	}
	if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("partial backup")
	}
	if _, err := b.Create(ctx, store.NewBackupID(), h.key); err == nil {
		t.Fatal("online backup published damaged image")
	}
	if _, err := b.Verify(ctx, online.ID, h.key); err != nil {
		t.Fatal("previous online snapshot", err)
	}
	restore()
}

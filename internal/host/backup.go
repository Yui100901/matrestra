package host

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/Yui100901/matrestra/internal/platform/config"
	"github.com/Yui100901/matrestra/internal/platform/store"
)

// Snapshot runs offline. In particular it must not migrate an older database
// just to take a pre-upgrade backup.
func Snapshot(ctx context.Context, op, path string, c config.Config) error {
	schemas, err := Schemas()
	if err != nil {
		return err
	}
	key, err := c.Key()
	if err != nil {
		return err
	}
	defer clear(key)
	switch op {
	case "create":
		if _, err := os.Stat(filepath.Join(c.Data, store.DatabaseFile)); err != nil {
			return errors.New("source database missing")
		}
		db, err := store.Open(ctx, c.Data, key)
		if err != nil {
			return safeError(err)
		}
		defer db.Close()
		err = db.Backup(ctx, path, key, schemas, store.Settings{Listen: c.Listen})
		return safeError(err)
	case "verify":
		return safeError(store.Verify(ctx, path, key, schemas))
	case "restore":
		return safeError(store.Restore(ctx, path, c.Data, key, schemas))
	default:
		return errors.New("expected backup create, verify or restore")
	}
}

func safeError(err error) error {
	if err == nil {
		return nil
	}
	for _, safe := range []error{store.ErrMigration, store.ErrSnapshot, store.ErrKey, store.ErrIntegrity, store.ErrInUse} {
		if errors.Is(err, safe) {
			return safe
		}
	}
	return errors.New("backup operation failed: check source, free space and new destination")
}

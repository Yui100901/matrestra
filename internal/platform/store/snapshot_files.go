package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"

	"github.com/Yui100901/matrestra/internal/platform/module"
)

type SnapshotCopy = module.SnapshotCopy
type SnapshotSource = module.SnapshotSource

// SnapshotSources uses the same compiled owners for CLI and online backups.
// Disabled modules may still own files, so use the installation, not the
// enabled set. The master key never crosses into module code.
func (db *DB) SnapshotSources(ctx context.Context, master []byte, schemas []Schema) ([]SnapshotSource, error) {
	var sources []SnapshotSource
	for _, schema := range schemas {
		spec := schema.Snapshot
		if spec == nil {
			continue
		}
		var key []byte
		if spec.KeyPurpose != "" {
			var err error
			key, err = db.Subkey(ctx, master, spec.KeyPurpose)
			if err != nil {
				return nil, err
			}
		}
		source, err := spec.Open(key)
		clear(key)
		if err != nil {
			return nil, err
		}
		sources = append(sources, source)
	}
	return sources, nil
}

// VACUUM INTO produces a standalone database without live WAL pages. This
// connection must never create sidecar files inside the snapshot.
func snapshotReader(path string) (*sql.DB, error) {
	name, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	return sql.Open("sqlite", dsn(name, true)+"&immutable=1")
}

// A complete inventory of existing files can still omit a committed file
// or faithfully copy damage that predates the backup. Check references in
// the staged database against that same staged tree before publishing it.
func (db *DB) checkSnapshotFiles(ctx context.Context, dir string, snapshot *sql.DB, key []byte, schemas []Schema) error {
	sources, err := db.SnapshotSources(ctx, key, schemas)
	if err != nil || len(sources) == 0 {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	check := func(directory, name string, validate func(*os.File) error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		f, _, err := openSnapshotMember(root, "files/"+directory+"/"+name)
		if err != nil {
			return err
		}
		return errors.Join(validate(f), f.Close())
	}
	for _, source := range sources {
		if err := source(ctx, snapshot, check); err != nil {
			return errors.Join(ErrSnapshot, err)
		}
	}
	return ctx.Err()
}

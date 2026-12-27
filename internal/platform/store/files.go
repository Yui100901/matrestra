package store

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// Files opens a module-owned directory covered by the existing offline
// snapshot and restore. Keep both components below the locked data root.
// A link (including one pointing inside the root) is not a module directory.
func (db *DB) Files(name string) (*os.Root, error) {
	if !filepath.IsLocal(name) || filepath.Base(name) != name || name == "." {
		return nil, fs.ErrInvalid
	}
	root, err := os.OpenRoot(db.dir)
	if err != nil {
		return nil, err
	}
	for _, dir := range []string{"files", name} {
		if e := root.Mkdir(dir, 0700); e != nil && !errors.Is(e, fs.ErrExist) {
			root.Close()
			return nil, e
		}
		info, e := root.Lstat(dir)
		if e != nil || !info.IsDir() {
			root.Close()
			return nil, ErrIntegrity
		}
		child, e := root.OpenRoot(dir)
		root.Close()
		if e != nil {
			return nil, e
		}
		actual, e := child.Stat(".")
		if e != nil || !os.SameFile(info, actual) {
			child.Close()
			return nil, ErrIntegrity
		}
		root = child
	}
	return root, nil
}

package store

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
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

// PublishFile writes and syncs a new module-owned file before committing
// its database reference. Existing content is never replaced.
func (db *DB) PublishFile(directory, name string, write func(*os.File) error) error {
	if !filepath.IsLocal(name) || filepath.Base(name) != name || name == "." {
		return fs.ErrInvalid
	}
	root, err := db.Files(directory)
	if err != nil {
		return err
	}
	defer root.Close()

	file, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	keep := false
	defer func() {
		if !keep {
			file.Close()
			root.Remove(name)
		}
	}()
	if err := write(file); err != nil {
		return err
	}
	if err := errors.Join(file.Sync(), file.Close()); err != nil {
		return err
	}
	if runtime.GOOS != "windows" {
		dir, err := root.Open(".")
		if err != nil {
			return err
		}
		if err := errors.Join(dir.Sync(), dir.Close()); err != nil {
			return err
		}
	}
	keep = true
	return nil
}

// OpenStored rejects non-regular members and racing name replacements.
func (db *DB) OpenStored(directory, name string) (*os.File, error) {
	if !filepath.IsLocal(name) || filepath.Base(name) != name || name == "." {
		return nil, fs.ErrInvalid
	}
	root, err := db.Files(directory)
	if err != nil {
		return nil, err
	}
	defer root.Close()

	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() {
		return nil, ErrIntegrity
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	actual, err := file.Stat()
	if err != nil || !os.SameFile(info, actual) {
		file.Close()
		return nil, ErrIntegrity
	}
	return file, nil
}

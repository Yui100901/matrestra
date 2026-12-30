package store

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Yui100901/matrestra/internal/platform/store/dbgen"
)

var ErrSnapshot = errors.New("incomplete or corrupt snapshot")

type Settings struct {
	Listen string `json:"listen"`
}

type manifest struct {
	Format  int                       `json:"format"`
	Modules []string                  `json:"modules"`
	Ledger  []dbgen.PlatformMigration `json:"ledger"`
	Digests map[string]string         `json:"sha256"`
	Online  *BackupRecord             `json:"online,omitempty"`
}

const (
	manifestLimit = 16 << 20
	metadata      = "manifest.json"
	signature     = "manifest.mac"
	configuration = "recovered.json"
)

func moduleIDs(schemas []Schema) []string {
	ids := make([]string, 0, len(schemas))
	for _, s := range schemas {
		ids = append(ids, s.Definition.ID)
	}
	slices.Sort(ids)
	return ids
}

// stage constructs only a new sibling directory. No existing database,
// snapshot or user file is replaced, including on partial failures.
func stage(dest string, build func(string) error) error {
	if _, err := os.Lstat(dest); !errors.Is(err, fs.ErrNotExist) {
		return errors.New("destination must not exist")
	}
	tmp, err := os.MkdirTemp(filepath.Dir(dest), ".matrestra-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if err := build(tmp); err != nil {
		return err
	}
	if _, err := os.Lstat(dest); !errors.Is(err, fs.ErrNotExist) {
		return errors.New("destination exists")
	}
	return os.Rename(tmp, dest)
}

func writeFile(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	return errors.Join(err, f.Sync(), f.Close())
}

func digest(root *os.Root, name string, target string) (string, error) {
	file, err := root.Open(name)
	if err != nil {
		return "", err
	}
	defer file.Close()
	h := sha256.New()
	if target != "" {
		if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			return "", err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return "", err
		}
		_, err = io.Copy(io.MultiWriter(out, h), file)
		if err := errors.Join(err, out.Sync(), out.Close()); err != nil {
			return "", err
		}
	} else if _, err := io.Copy(h, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// copyTree handles only regular files under files/. A symlink must never
// smuggle a key or an unrelated file into a backup.
func copyTree(src, dst string, fromData bool) (map[string]string, error) {
	root, err := os.OpenRoot(src)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	sums := map[string]string{}
	top := "."
	if fromData {
		top = "files"
		if _, err := root.Lstat(top); errors.Is(err, fs.ErrNotExist) {
			return sums, nil
		}
	}
	err = fs.WalkDir(root.FS(), top, func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if name == "." {
			return nil
		}
		if d.IsDir() {
			if name != "files" && !strings.HasPrefix(name, "files/") {
				return ErrSnapshot
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return ErrSnapshot
		}
		if name == metadata || name == signature {
			return nil
		}
		if name != DatabaseFile && name != configuration && !strings.HasPrefix(name, "files/") {
			return ErrSnapshot
		}
		local, err := filepath.Localize(name)
		if err != nil {
			return err
		}
		sum, err := digest(root, local, filepath.Join(dst, local))
		if err != nil {
			return err
		}
		sums[name] = sum
		return nil
	})
	return sums, err
}

// Backup is an offline operation. The process lock excludes a running host.
// VACUUM INTO includes committed WAL pages without copying live sidecar files.
func (db *DB) Backup(ctx context.Context, dest string, key []byte, schemas []Schema, settings Settings) error {
	if err := separate(db.dir, dest); err != nil {
		return err
	}
	if err := checkKey(ctx, db.reader, key); err != nil {
		return err
	}
	if err := db.Validate(ctx, schemas); err != nil {
		return err
	}
	return stage(dest, func(tmp string) error {
		conn, err := db.writer.Conn(ctx)
		if err != nil {
			return err
		}
		defer conn.Close()
		rows, err := dbgen.New(conn).Ledger(ctx)
		if err != nil {
			return err
		}
		if _, err = conn.ExecContext(ctx, "VACUUM INTO ?", filepath.Join(tmp, DatabaseFile)); err != nil {
			return err
		}
		data, err := json.Marshal(settings)
		if err != nil {
			return err
		}
		if err := writeFile(filepath.Join(tmp, configuration), data); err != nil {
			return err
		}
		sums, err := copyTree(db.dir, tmp, true)
		if err != nil {
			return err
		}
		snapshot, err := snapshotReader(filepath.Join(tmp, DatabaseFile))
		if err != nil {
			return err
		}
		if err := errors.Join(db.checkSnapshotFiles(ctx, tmp, snapshot, key, schemas), snapshot.Close()); err != nil {
			return err
		}
		root, err := os.OpenRoot(tmp)
		if err != nil {
			return err
		}
		defer root.Close()
		for _, name := range []string{DatabaseFile, configuration} {
			sums[name], err = digest(root, name, "")
			if err != nil {
				return err
			}
		}
		return writeManifest(tmp, key, manifest{Format: 1, Modules: moduleIDs(schemas), Ledger: rows, Digests: sums})
	})
}

// Publish only manifests that inspect can read. This limit applies to
// encoded metadata, not to the contents of any archived file.
func encodeManifest(m manifest) ([]byte, error) {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return nil, err
	}
	if len(data) > manifestLimit {
		return nil, fmt.Errorf("%w: manifest exceeds %d bytes", ErrSnapshot, manifestLimit)
	}
	return data, nil
}

func writeManifest(tmp string, key []byte, m manifest) error {
	data, err := encodeManifest(m)
	if err != nil {
		return err
	}
	if err := writeFile(filepath.Join(tmp, metadata), data); err != nil {
		return err
	}
	return writeFile(filepath.Join(tmp, signature), []byte(mac(key, "snapshot-v1", data)))
}

func separate(src, dest string) error {
	root, err := filepath.EvalSymlinks(src)
	if err != nil {
		return err
	}
	root, err = filepath.Abs(root)
	if err != nil {
		return err
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(dest))
	if err != nil {
		return err
	}
	parent, err = filepath.Abs(parent)
	if err != nil {
		return err
	}
	if rel, err := filepath.Rel(root, parent); err == nil && filepath.IsLocal(rel) {
		return errors.New("destination inside source")
	}
	return nil
}

func inspect(src string, key []byte) (manifest, error) {
	var m manifest
	root, err := os.OpenRoot(src)
	if err != nil {
		return m, err
	}
	defer root.Close()
	for name, limit := range map[string]int64{metadata: manifestLimit, signature: 64} {
		st, err := root.Lstat(name)
		if err != nil || !st.Mode().IsRegular() || st.Size() > limit {
			return m, ErrSnapshot
		}
	}
	data, err := root.ReadFile(metadata)
	if err != nil {
		return m, err
	}
	tag, err := root.ReadFile(signature)
	if err != nil {
		return m, err
	}
	if len(key) != 32 || !hmac.Equal(tag, []byte(mac(key, "snapshot-v1", data))) {
		return m, fmt.Errorf("%w or snapshot signature invalid", ErrKey)
	}
	if json.Unmarshal(data, &m) != nil || m.Format != 1 || m.Digests[DatabaseFile] == "" || m.Digests[configuration] == "" {
		return m, ErrSnapshot
	}
	return m, nil
}

// Restore verifies an isolated copy before opening it, then persists a freeze
// before making the new directory visible. Verification never changes src.
func Restore(ctx context.Context, src, dest string, key []byte, schemas []Schema) error {
	if err := separate(src, dest); err != nil {
		return err
	}
	m, err := inspect(src, key)
	if err != nil {
		return err
	}
	if !slices.Equal(m.Modules, moduleIDs(schemas)) {
		return ErrMigration
	}
	return stage(dest, func(tmp string) error {
		sums, err := copyTree(src, tmp, false)
		if err != nil {
			return err
		}
		if !maps.Equal(m.Digests, sums) {
			return ErrSnapshot
		}
		db, err := Open(ctx, tmp, key)
		if err != nil {
			return err
		}
		closed := false
		defer func() {
			if !closed {
				_ = db.Close()
			}
		}()
		if err := db.Validate(ctx, schemas); err != nil {
			return err
		}
		actual, err := dbgen.New(db.reader).Ledger(ctx)
		if err != nil || !slices.Equal(m.Ledger, actual) {
			return ErrMigration
		}
		if err := db.checkSnapshotFiles(ctx, tmp, db.reader, key, schemas); err != nil {
			return err
		}
		if err := db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
			return dbgen.New(tx).SetFrozen(ctx, 1)
		}); err != nil {
			return err
		}
		closed = true
		return db.Close()
	})
}

func Verify(ctx context.Context, src string, key []byte, schemas []Schema) error {
	return verifyIn(ctx, src, key, schemas, "")
}

func verifyIn(ctx context.Context, src string, key []byte, schemas []Schema, parent string) error {
	temp, err := os.MkdirTemp(parent, "matrestra-verify-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temp)
	return Restore(ctx, src, filepath.Join(temp, "check"), key, schemas)
}

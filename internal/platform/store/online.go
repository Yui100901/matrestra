package store

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"time"

	"github.com/Yui100901/matrestra/internal/platform/store/dbgen"
)

// A source reads references only from the immutable SQLite snapshot. Its
// validator runs against the staged copy, never against a second live read.
type SnapshotCopy func(directory, name string, validate func(*os.File) error) error
type SnapshotSource func(context.Context, *sql.DB, SnapshotCopy) error

type InstanceBackups struct {
	DB      *DB
	Schemas []Schema
	WebDir  string
	Sources []SnapshotSource
}

type BackupRecord struct {
	ID       string `json:"id"`
	Instance string `json:"instance"`
	Created  int64  `json:"created"`
	Bytes    int64  `json:"bytes"`
	Files    int    `json:"files"`
	Modules  int    `json:"modules"`
}

const backupDirectory = "instance-backups"

var backupID = regexp.MustCompile("^[0-9a-f]{32}$")

func NewBackupID() string {
	var id [16]byte
	rand.Read(id[:])
	return hex.EncodeToString(id[:])
}

func ValidBackupID(id string) bool { return backupID.MatchString(id) }

func (b *InstanceBackups) directory(create bool) (string, error) {
	path := filepath.Join(b.DB.dir, backupDirectory)
	if b.WebDir != "" {
		web, err := filepath.EvalSymlinks(b.WebDir)
		if err != nil || separate(web, path) != nil {
			return "", ErrSnapshot
		}
	}
	if create {
		if err := os.Mkdir(path, 0700); err != nil && !errors.Is(err, fs.ErrExist) {
			return "", err
		}
	}
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.IsDir() || runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		return "", ErrSnapshot
	}
	if b.WebDir != "" && separate(path, filepath.Join(b.WebDir, "index.html")) != nil {
		return "", ErrSnapshot
	}
	return path, nil
}

func (b *InstanceBackups) identity(ctx context.Context, key []byte) (string, error) {
	if err := checkKey(ctx, b.DB.reader, key); err != nil {
		return "", err
	}
	row, err := dbgen.New(b.DB.reader).Instance(ctx)
	return row.InstanceID, err
}

func readOnline(dir, id, instance string, key []byte) (manifest, error) {
	if !ValidBackupID(id) {
		return manifest{}, ErrSnapshot
	}
	path := filepath.Join(dir, id)
	if info, err := os.Lstat(path); err != nil || !info.IsDir() {
		return manifest{}, ErrSnapshot
	}
	m, err := inspect(path, key)
	if err != nil || m.Online == nil || m.Online.Instance != instance || m.Online.ID != id || m.Online.Files != len(m.Digests) || m.Online.Modules != len(m.Modules) {
		return manifest{}, ErrSnapshot
	}
	return m, nil
}

// List authenticates metadata only. A full verification requires a separate
// operation and is repeated before every export.
func (b *InstanceBackups) List(ctx context.Context, key []byte) ([]BackupRecord, int, error) {
	instance, err := b.identity(ctx, key)
	if err != nil {
		return nil, 0, err
	}
	dir, err := b.directory(false)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, 0, err
	}
	var rows []BackupRecord
	skipped := 0
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		if !ValidBackupID(entry.Name()) {
			continue
		}
		m, err := readOnline(dir, entry.Name(), instance, key)
		if err != nil {
			skipped++
			continue
		}
		rows = append(rows, *m.Online)
	}
	slices.SortFunc(rows, func(a, b BackupRecord) int { return cmp.Compare(b.Created, a.Created) })
	return rows, skipped, nil
}

// vacuumSnapshot uses a private mode=ro connection, never the application's
// writer. SQLite needs query_only off solely to write the new output file.
func (db *DB) vacuumSnapshot(ctx context.Context, dest string) error {
	filename := filepath.Join(db.dir, DatabaseFile)
	if st, err := os.Lstat(filename); err != nil || !st.Mode().IsRegular() {
		return ErrSnapshot
	}
	ro, err := sql.Open("sqlite", dsn(filename, true))
	if err != nil {
		return err
	}
	defer ro.Close()
	conn, err := ro.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "PRAGMA query_only=OFF"); err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, "VACUUM INTO ?", dest); err != nil {
		return err
	}
	return os.Chmod(dest, 0600)
}

func (b *InstanceBackups) Create(ctx context.Context, id string, key []byte) (BackupRecord, error) {
	if !ValidBackupID(id) {
		return BackupRecord{}, ErrSnapshot
	}
	instance, err := b.identity(ctx, key)
	if err != nil {
		return BackupRecord{}, err
	}
	dir, err := b.directory(true)
	if err != nil {
		return BackupRecord{}, err
	}
	row := BackupRecord{Instance: instance, ID: id, Created: time.Now().UnixMilli(), Modules: len(b.Schemas)}
	err = stage(filepath.Join(dir, id), func(tmp string) error {
		if err := b.capture(ctx, tmp, key, &row); err != nil {
			return err
		}
		if err := verifyIn(ctx, tmp, key, b.Schemas, dir); err != nil {
			return err
		}
		return ctx.Err()
	})
	if err != nil {
		return BackupRecord{}, err
	}
	return row, nil
}

func (b *InstanceBackups) capture(ctx context.Context, tmp string, key []byte, row *BackupRecord) error {
	dest := filepath.Join(tmp, DatabaseFile)
	if err := b.DB.vacuumSnapshot(ctx, dest); err != nil {
		return err
	}
	db, err := sql.Open("sqlite", dsn(dest, true)+"&immutable=1")
	if err != nil {
		return err
	}
	defer db.Close()
	if err := checkKey(ctx, db, key); err != nil {
		return err
	}
	q := dbgen.New(db)
	identity, err := q.Instance(ctx)
	if err != nil || identity.InstanceID != row.Instance {
		return ErrSnapshot
	}
	ledger, err := q.Ledger(ctx)
	if err != nil {
		return err
	}
	m := manifest{Format: 1, Modules: moduleIDs(b.Schemas), Ledger: ledger, Digests: map[string]string{}, Online: row}
	// An archived module may own blobs that this build cannot enumerate.
	// In that case the complete offline backup is still available.
	for _, entry := range ledger {
		if !slices.Contains(m.Modules, entry.Module) {
			return ErrMigration
		}
	}
	config, err := json.Marshal(Settings{})
	if err != nil {
		return err
	}
	if err := writeFile(filepath.Join(tmp, configuration), config); err != nil {
		return err
	}
	root, err := os.OpenRoot(tmp)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, name := range []string{DatabaseFile, configuration} {
		info, err := root.Stat(name)
		if err != nil {
			return err
		}
		row.Bytes += info.Size()
		m.Digests[name], err = digest(root, name, "")
		if err != nil {
			return err
		}
	}
	sourceRoot, err := os.OpenRoot(b.DB.dir)
	if err != nil {
		return err
	}
	defer sourceRoot.Close()
	add := func(directory, name string, validate func(*os.File) error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		relative := "files/" + directory + "/" + name
		file, _, err := openSnapshotMember(sourceRoot, relative)
		if err != nil {
			return err
		}
		defer file.Close()
		local := filepath.FromSlash(relative)
		if err := root.MkdirAll(filepath.Dir(local), 0700); err != nil {
			return err
		}
		f, err := root.OpenFile(local, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
		if err != nil {
			return err
		}
		defer f.Close()
		h := sha256.New()
		size, err := io.Copy(io.MultiWriter(h, f), contextFile{ctx, file})
		if err != nil {
			return err
		}
		if err := f.Sync(); err != nil {
			return err
		}
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return err
		}
		if err := validate(f); err != nil {
			return errors.Join(ErrSnapshot, err)
		}
		m.Digests[relative] = hex.EncodeToString(h.Sum(nil))
		row.Bytes += size
		return nil
	}
	for _, source := range b.Sources {
		if err := source(ctx, db, add); err != nil {
			return err
		}
	}
	row.Files = len(m.Digests)
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if err := writeFile(filepath.Join(tmp, metadata), data); err != nil {
		return err
	}
	return writeFile(filepath.Join(tmp, signature), []byte(mac(key, "snapshot-v1", data)))
}

type contextFile struct {
	ctx  context.Context
	file *os.File
}

func (r contextFile) Read(buf []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.file.Read(buf)
}

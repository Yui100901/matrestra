// Package store owns SQLite access. Jobs, audit and module commands share the
// same writer transaction. Never perform network I/O inside a write callback.
package store

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/Yui100901/matrestra/internal/platform/store/dbgen"
	"github.com/gofrs/flock"
	"modernc.org/sqlite"
)

const (
	DatabaseFile = "matrestra.sqlite"
	WriteTimeout = 3 * time.Second
	MaxReaders   = 4
)

var (
	ErrInUse     = errors.New("data directory is already in use")
	ErrKey       = errors.New("master key missing or mismatched")
	ErrIntegrity = errors.New("database integrity check failed")
	ErrBusy      = errors.New("storage temporarily busy")
)

//go:embed bootstrap.sql
var bootstrap string

type DB struct {
	plans      writerPlans
	writer     *sql.DB
	reader     *sql.DB
	dir        string
	archiveKey []byte
	failed     atomic.Uint64
	lock       *flock.Flock
}

type Stats struct {
	Reads, Writes sql.DBStats
	FailedWrites  uint64
}

func (db *DB) Stats() Stats  { return Stats{db.reader.Stats(), db.writer.Stats(), db.failed.Load()} }
func (db *DB) Read() *sql.DB { return db.reader }
func (db *DB) Close() error {
	return errors.Join(db.reader.Close(), db.plans.close(), db.writer.Close(), db.lock.Close())
}

func dsn(filename string, read bool) string {
	name := filepath.ToSlash(filename)
	if runtime.GOOS == "windows" {
		name = "/" + name
	}
	u := url.URL{Scheme: "file", Path: name}
	q := u.Query()
	for _, pragma := range []string{"busy_timeout(750)", "foreign_keys(1)", "synchronous(FULL)"} {
		q.Add("_pragma", pragma)
	}
	if read {
		q.Set("mode", "ro")
		q.Add("_pragma", "query_only(1)")
	} else {
		q.Add("_pragma", "journal_mode(WAL)")
		q.Set("_txlock", "immediate")
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// Open binds the database to an independent key and checks its metadata.
// It does not run migrations automatically.
func Open(ctx context.Context, dir string, key []byte) (*DB, error) {
	if len(key) != 32 {
		return nil, ErrKey
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	filename := filepath.Join(dir, DatabaseFile)
	if st, err := os.Lstat(filename); err == nil {
		if !st.Mode().IsRegular() || st.Size() == 0 {
			return nil, ErrIntegrity
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	lock := flock.New(filepath.Join(dir, ".writer.lock"))
	locked, err := lock.TryLock()
	if err != nil {
		return nil, err
	}
	if !locked {
		return nil, ErrInUse
	}
	opened := false
	defer func() {
		if !opened {
			_ = lock.Close()
		}
	}()
	writer, err := sql.Open("sqlite", dsn(filename, false))
	if err != nil {
		return nil, err
	}
	writer.SetMaxOpenConns(1)
	writer.SetMaxIdleConns(1)
	reader, err := sql.Open("sqlite", dsn(filename, true))
	if err != nil {
		writer.Close()
		return nil, err
	}
	reader.SetMaxOpenConns(MaxReaders)
	reader.SetMaxIdleConns(MaxReaders)
	db := &DB{writer: writer, reader: reader, dir: dir, lock: lock}
	opened = true
	if err := db.initialize(ctx, key); err != nil {
		db.Close()
		return nil, err
	}
	db.archiveKey, err = db.Subkey(ctx, key, "module-archives")
	if err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func mac(key []byte, domain string, body []byte) string {
	h := hmac.New(sha256.New, key)
	_, _ = h.Write([]byte(domain + "\x00"))
	_, _ = h.Write(body)
	return hex.EncodeToString(h.Sum(nil))
}

func (db *DB) initialize(ctx context.Context, key []byte) error {
	var mode string
	if err := db.writer.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode); err != nil || mode != "wal" {
		return fmt.Errorf("%w: WAL unavailable", ErrIntegrity)
	}
	if err := db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_schema WHERE type='table' AND name NOT LIKE 'sqlite_%'").Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			id := rand.Text()
			if _, err := tx.ExecContext(ctx, bootstrap); err != nil {
				return err
			}
			_, err := tx.ExecContext(ctx, "INSERT INTO platform_instance VALUES (1,?,?,0)", id, mac(key, "instance", []byte(id)))
			return err
		}
		return checkKey(ctx, tx, key)
	}); err != nil {
		return err
	}
	return db.Check(ctx)
}

func checkKey(ctx context.Context, q dbgen.DBTX, key []byte) error {
	instance, err := dbgen.New(q).Instance(ctx)
	if err != nil {
		return ErrIntegrity
	}
	if !hmac.Equal([]byte(instance.KeyCheck), []byte(mac(key, "instance", []byte(instance.InstanceID)))) {
		return ErrKey
	}
	return nil
}

func (db *DB) Check(ctx context.Context) error {
	var result string
	if err := db.reader.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&result); err != nil || result != "ok" {
		return ErrIntegrity
	}
	rows, err := db.reader.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return err
	}
	defer rows.Close()
	if rows.Next() || rows.Err() != nil {
		return ErrIntegrity
	}
	return nil
}

func (db *DB) Frozen(ctx context.Context) (bool, error) {
	row, err := dbgen.New(db.reader).Instance(ctx)
	return row.Frozen != 0, err
}

// IsBusy also recognizes extended SQLite result codes. Keep the driver
// and potentially sensitive database errors inside the storage layer.
func IsBusy(err error) bool {
	if errors.Is(err, ErrBusy) {
		return true
	}
	var driver *sqlite.Error
	if errors.As(err, &driver) {
		switch driver.Code() & 255 {
		case 5, 6: // SQLITE_BUSY, SQLITE_LOCKED
			return true
		}
	}
	return false
}

// View uses the read-only WAL connection pool. Session, permissions and
// response data are taken from one snapshot without reserving the writer.
func (db *DB) View(ctx context.Context, fn func(context.Context, *sql.Tx) error) error {
	tx, err := db.reader.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = fn(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

// Write never retries a callback. A timeout, cancellation or panic rolls back.
func (db *DB) Write(ctx context.Context, fn func(context.Context, *sql.Tx) error) (err error) {
	parent := ctx
	ctx, cancel := context.WithTimeout(ctx, WriteTimeout)
	defer cancel()
	defer func() {
		if err != nil {
			db.failed.Add(1)
		}
	}()
	tx, err := db.writer.BeginTx(ctx, nil)
	if err != nil {
		if parent.Err() == nil && errors.Is(err, context.DeadlineExceeded) {
			return ErrBusy
		}
		return err
	}
	defer tx.Rollback()
	if err := fn(ctx, tx); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return tx.Commit()
}

package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Yui100901/matrestra/internal/platform/module"
	"github.com/Yui100901/matrestra/internal/platform/store/dbgen"
	"github.com/pressly/goose/v3"
)

var ErrMigration = errors.New("migration history or schema mismatch")

// Schema binds an installed module to its forward-only DDL and the owner
// of any immutable files referenced by those tables.
type Schema struct {
	Definition module.Definition
	Files      fs.FS
	Snapshot   *module.SnapshotFiles
}

type step struct {
	version                            int64
	owner, dependencies, checksum, sql string
}

func migrationDigest(sql string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(sql)))
}

// Windows checkouts previously embedded CRLF, including the final newline.
// Execute and record LF on all new installs. Never trim, add a missing final
// newline, or reinterpret a file with mixed endings or a bare CR.
func migrationSQL(raw string) (string, error) {
	if strings.Contains(raw, "\r") && strings.ContainsAny(strings.ReplaceAll(raw, "\r\n", ""), "\r\n") {
		return "", ErrMigration
	}
	if strings.TrimSpace(raw) == "" {
		return "", ErrMigration
	}
	return strings.ReplaceAll(raw, "\r\n", "\n"), nil
}

func (s step) matches(row dbgen.PlatformMigration) bool {
	if row.Module != s.owner || row.Version != s.version || row.Dependencies != s.dependencies {
		return false
	}
	if row.Checksum == s.checksum {
		return true
	}
	// Retained modules have no embedded SQL. Only the exact signed value
	// may authorize an offline record. Never derive an alternative from DB data.
	return s.sql != "" && row.Checksum == migrationDigest(strings.ReplaceAll(s.sql, "\n", "\r\n"))
}

func steps(s Schema) ([]step, error) {
	if s.Files == nil {
		return nil, nil
	}
	names, err := fs.Glob(s.Files, "migrations/*.sql")
	if err != nil {
		return nil, err
	}
	var out []step
	for i, name := range names {
		prefix, _, ok := strings.Cut(strings.TrimPrefix(name, "migrations/"), "_")
		version, err := strconv.ParseInt(prefix, 10, 64)
		if !ok || err != nil || version != int64(i+1) {
			return nil, fmt.Errorf("%w: %s migration order", ErrMigration, s.Definition.ID)
		}
		raw, err := fs.ReadFile(s.Files, name)
		if err != nil {
			return nil, err
		}
		ddl, err := migrationSQL(string(raw))
		if err != nil {
			return nil, fmt.Errorf("%w: %s migration %d format", err, s.Definition.ID, version)
		}
		out = append(out, step{version, s.Definition.ID, strings.Join(s.Definition.Requires, ","), migrationDigest(ddl), ddl})
	}
	return out, nil
}

func (s step) gooseMigration() *goose.Migration {
	return goose.NewGoMigration(s.version, &goose.GoFunc{RunTx: func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, s.sql); err != nil {
			return err
		}
		return dbgen.New(tx).RecordMigration(ctx, dbgen.RecordMigrationParams{
			Module: s.owner, Version: s.version, Dependencies: s.dependencies, Checksum: s.checksum, AppliedAt: time.Now().UTC().UnixMilli(),
		})
	}}, nil)
}

// plan validates the entire installed ledger before the first migration writes.
// A package cannot silently drop a module already present in the data directory.
func (db *DB) plan(ctx context.Context, schemas []Schema, exact bool) ([]*goose.Provider, error) {
	var defs []module.Definition
	all := map[string][]step{}
	for _, s := range schemas {
		defs = append(defs, s.Definition)
		list, err := steps(s)
		if err != nil {
			return nil, err
		}
		all[s.Definition.ID] = list
	}
	// A retained schema cannot fulfill a runtime dependency. Validate the
	// installed selection independently before considering offline records.
	if _, err := module.Resolve(defs); err != nil {
		return nil, err
	}
	retained, err := db.archives(ctx, all)
	if err != nil {
		return nil, err
	}
	for id, record := range retained {
		defs = append(defs, record.Definition)
		for i, digest := range record.Checksums {
			all[id] = append(all[id], step{version: int64(i + 1), owner: id, dependencies: strings.Join(record.Definition.Requires, ","), checksum: digest})
		}
	}
	ordered, err := module.Resolve(defs)
	if err != nil {
		return nil, err
	}
	ledger, err := dbgen.New(db.writer).Ledger(ctx)
	if err != nil {
		return nil, err
	}
	applied := map[string]int64{}
	for _, entry := range ledger {
		list := all[entry.Module]
		if entry.Version != applied[entry.Module]+1 || entry.Version > int64(len(list)) {
			return nil, fmt.Errorf("%w: %s version %d", ErrMigration, entry.Module, entry.Version)
		}
		s := list[entry.Version-1]
		if !s.matches(entry) {
			return nil, fmt.Errorf("%w: %s version %d checksum or dependencies", ErrMigration, s.owner, s.version)
		}
		applied[entry.Module]++
	}
	var providers []*goose.Provider
	for _, def := range ordered {
		list := all[def.ID]
		count := applied[def.ID]
		_, offline := retained[def.ID]
		if (exact || offline) && count != int64(len(list)) {
			return nil, ErrMigration
		}
		if exact || offline {
			for _, table := range def.Tables {
				var present int
				if err := db.writer.QueryRowContext(ctx, "SELECT 1 FROM sqlite_schema WHERE type='table' AND name=?", table).Scan(&present); err != nil {
					return nil, fmt.Errorf("%w: %s table missing", ErrMigration, def.ID)
				}
			}
		}
		if len(list) == 0 {
			continue
		}
		var migrations []*goose.Migration
		for _, s := range list {
			migrations = append(migrations, s.gooseMigration())
		}
		name := "goose_" + def.ID
		// Never recreate lost version metadata for a previously migrated schema.
		if count > 0 {
			var n int
			if err := db.writer.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_schema WHERE type='table' AND name=?", name).Scan(&n); err != nil || n != 1 {
				return nil, ErrMigration
			}
		}
		provider, err := goose.NewProvider(goose.DialectSQLite3, db.writer, nil, goose.WithTableName(name), goose.WithDisableGlobalRegistry(true), goose.WithGoMigrations(migrations...))
		if err != nil {
			return nil, err
		}
		status, err := provider.Status(ctx)
		if err != nil {
			return nil, err
		}
		var versions []int64
		for _, m := range status {
			if m.State == goose.StateApplied {
				versions = append(versions, m.Source.Version)
			}
		}
		if int64(len(versions)) != count || !slices.IsSorted(versions) || (count > 0 && versions[len(versions)-1] != count) {
			return nil, ErrMigration
		}
		current, err := provider.GetDBVersion(ctx)
		if err != nil || current != count {
			return nil, ErrMigration
		}
		if !offline {
			providers = append(providers, provider)
		}
	}
	return providers, nil
}

func (db *DB) Migrate(ctx context.Context, schemas []Schema) error {
	providers, err := db.plan(ctx, schemas, false)
	if err != nil {
		return err
	}
	for _, p := range providers {
		if _, err := p.Up(ctx); err != nil {
			return fmt.Errorf("upgrade: %w", err)
		}
	}
	return db.Validate(ctx, schemas)
}

func (db *DB) Validate(ctx context.Context, schemas []Schema) error {
	if _, err := db.plan(ctx, schemas, true); err != nil {
		return err
	}
	return db.Check(ctx)
}

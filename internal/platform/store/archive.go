package store

import (
	"context"
	"crypto/hmac"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Yui100901/matrestra/internal/platform/module"
	"github.com/Yui100901/matrestra/internal/platform/store/dbgen"
)

// Only metadata authenticated by a package containing the real migrations
// may stand in for them. Never execute a migration loaded from a database.
type archived struct {
	Definition module.Definition
	Revision   int64
	Checksums  []string
}

func disabledRevision(ctx context.Context, q dbgen.DBTX, id string) (int64, error) {
	var revision int64
	err := q.QueryRowContext(ctx, `SELECT revision FROM module_states WHERE module=? AND state='disabled'
 AND NOT EXISTS(SELECT 1 FROM module_requests WHERE module=? AND received_at IS NULL AND abandoned_at IS NULL)
 AND NOT EXISTS(SELECT 1 FROM jobs WHERE module=? AND state NOT IN ('done','failed'))
 AND NOT EXISTS(SELECT 1 FROM outbox WHERE module=? AND state IN ('pending','review'))
 AND NOT EXISTS(SELECT 1 FROM schedules WHERE module=?)`, id, id, id, id, id).Scan(&revision)
	if err != nil {
		return 0, ErrMigration
	}
	return revision, nil
}

// ArchiveSchema is called under the offline instance lock, immediately after
// the normal full package check and in the same transaction as the audit.
func (db *DB) ArchiveSchema(ctx context.Context, tx *sql.Tx, b module.Bundle) error {
	if !b.Retainable {
		return ErrMigration
	}
	def, err := module.Parse(b.Manifest)
	if err != nil || def.ID == "platform" || def.ID == "iam" {
		return ErrMigration
	}
	revision, err := disabledRevision(ctx, tx, def.ID)
	if err != nil {
		return err
	}
	list, err := steps(Schema{Definition: def, Files: b.Migrations})
	if err != nil || len(list) == 0 {
		return ErrMigration
	}
	record := archived{Definition: def, Revision: revision}
	// Preserve the exact applied checksums, including legacy Windows rows.
	// Only sign an unbroken sequence verified against the installed module.
	history, err := dbgen.New(tx).Ledger(ctx)
	if err != nil {
		return err
	}
	for _, row := range history {
		if row.Module != def.ID {
			continue
		}
		i := len(record.Checksums)
		if i >= len(list) || !list[i].matches(row) {
			return ErrMigration
		}
		record.Checksums = append(record.Checksums, row.Checksum)
	}
	if len(record.Checksums) != len(list) {
		return ErrMigration
	}
	raw, err := json.Marshal(record)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO module_archives(module,record,signature) VALUES(?,?,?)
 ON CONFLICT(module) DO UPDATE SET record=excluded.record,signature=excluded.signature`,
		def.ID, raw, mac(db.archiveKey, "schema-v1", raw))
	return err
}

func (db *DB) verifiedArchive(id string, raw []byte, signature sql.NullString) (archived, error) {
	if !signature.Valid || !hmac.Equal([]byte(signature.String), []byte(mac(db.archiveKey, "schema-v1", raw))) {
		return archived{}, ErrMigration
	}
	var entry archived
	if json.Unmarshal(raw, &entry) != nil || entry.Definition.ID != id || len(entry.Checksums) == 0 {
		return archived{}, ErrMigration
	}
	return entry, nil
}

// ArchivedAt distinguishes the first activation of a retained module from
// later transitions. Keep the signed record even after its revision is stale.
func (db *DB) ArchivedAt(ctx context.Context, tx *sql.Tx, id string, revision int64) (bool, error) {
	var raw []byte
	var signature sql.NullString
	err := tx.QueryRowContext(ctx, "SELECT record,signature FROM module_archives WHERE module=?", id).Scan(&raw, &signature)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	entry, err := db.verifiedArchive(id, raw, signature)
	return err == nil && entry.Revision == revision, err
}

func (db *DB) archives(ctx context.Context, installed map[string][]step) (map[string]archived, error) {
	out := map[string]archived{}
	var present int
	if err := db.reader.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_schema WHERE type='table' AND name='module_archives'").Scan(&present); err != nil {
		return nil, err
	}
	if present == 0 {
		return out, nil
	}
	rows, err := db.reader.QueryContext(ctx, `SELECT s.module,a.record,a.signature FROM module_states s
 LEFT JOIN module_archives a ON s.module=a.module`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var raw []byte
		var signature sql.NullString
		if err := rows.Scan(&id, &raw, &signature); err != nil {
			return nil, err
		}
		if _, ok := installed[id]; ok {
			continue
		}
		entry, err := db.verifiedArchive(id, raw, signature)
		if err != nil {
			return nil, err
		}
		revision, err := disabledRevision(ctx, db.writer, id)
		if err != nil || revision != entry.Revision {
			return nil, ErrMigration
		}
		out[id] = entry
	}
	return out, rows.Err()
}

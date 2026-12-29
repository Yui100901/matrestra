package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/internal/platform"
	"github.com/Yui100901/matrestra/internal/platform/module"
	"github.com/Yui100901/matrestra/internal/platform/store/dbgen"
)

const createLights = "CREATE TABLE lights (id INTEGER PRIMARY KEY);\nINSERT INTO lights VALUES (7);\n"

func legacyDigest(sql string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(sql)))
}

func TestMigrationCheckoutCompatibility(t *testing.T) {
	ctx := t.Context()
	windows := strings.ReplaceAll(createLights, "\n", "\r\n")
	const next = "ALTER TABLE lights ADD COLUMN watts INTEGER DEFAULT 3;\n"
	for _, test := range []struct {
		name, initial, update string
	}{
		{"CRLF to LF", windows, createLights},
		{"LF to CRLF", createLights, windows},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir, k := t.TempDir(), key()
			db := database(t, dir, k)
			if err := db.Migrate(ctx, []Schema{schema("lights", nil, test.initial)}); err != nil {
				t.Fatal(err)
			}
			ledger, err := dbgen.New(db.reader).Ledger(ctx)
			if err != nil || len(ledger) != 1 || ledger[0].Checksum != legacyDigest(createLights) {
				t.Fatal("new ledger must use LF", err)
			}
			// Prior releases stored the digest of the file as checked out.
			first := ledger[0]
			first.Checksum = legacyDigest(test.initial)
			if _, err := db.writer.Exec("UPDATE platform_migrations SET checksum=? WHERE module='lights' AND version=1", first.Checksum); err != nil {
				t.Fatal(err)
			}
			dest := filepath.Join(t.TempDir(), "snapshot")
			if err := db.Backup(ctx, dest, k, []Schema{schema("lights", nil, test.initial)}, Settings{Listen: "127.0.0.1:7331"}); err != nil {
				t.Fatal(err)
			}
			if err := Verify(ctx, dest, k, []Schema{schema("lights", nil, test.update)}); err != nil {
				t.Fatal("verify snapshot without rewriting its ledger", err)
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			db = database(t, dir, k)
			for _, current := range []string{test.update, test.initial} {
				if err := db.Migrate(ctx, []Schema{schema("lights", nil, current, strings.ReplaceAll(next, "\n", "\r\n"))}); err != nil {
					t.Fatal(err)
				}
				ledger, err = dbgen.New(db.reader).Ledger(ctx)
				if err != nil || len(ledger) != 2 || ledger[0] != first || ledger[1].Checksum != legacyDigest(next) {
					t.Fatal("changed applied history or unexpected new digest", err)
				}
				var watts int
				if err := db.reader.QueryRow("SELECT watts FROM lights WHERE id=7").Scan(&watts); err != nil || watts != 3 {
					t.Fatal("missing historical row", err)
				}
			}
			for _, changed := range []string{
				strings.Replace(createLights, "7", "8", 1), createLights + " ", strings.TrimSuffix(createLights, "\n"),
				strings.Replace(createLights, "\n", "\r\n", 1), strings.ReplaceAll(createLights, "\n", "\r"),
			} {
				if err := db.Migrate(ctx, []Schema{schema("lights", nil, changed, next)}); !errors.Is(err, ErrMigration) {
					t.Fatal("modified migration accepted", err)
				}
			}
			if _, err := db.writer.Exec("UPDATE platform_migrations SET dependencies='other' WHERE module='lights' AND version=1"); err != nil {
				t.Fatal(err)
			}
			if err := db.Validate(ctx, []Schema{schema("lights", nil, test.update, next)}); !errors.Is(err, ErrMigration) {
				t.Fatal("wrong dependencies accepted", err)
			}
		})
	}
}

func TestArchivePreservesAppliedWindowsChecksum(t *testing.T) {
	ctx := t.Context()
	db := database(t, t.TempDir(), key())
	base, err := module.Parse(platform.Manifest)
	if err != nil {
		t.Fatal(err)
	}
	kernel := Schema{Definition: base, Files: platform.Migrations}
	bundle := module.Bundle{Manifest: []byte(`{"id":"lights","provides":["rooms"],"requires":["platform"],"tables":["lights"]}`),
		Retainable: true, Migrations: schema("lights", nil, createLights).Files}
	def, err := module.Parse(bundle.Manifest)
	if err != nil {
		t.Fatal(err)
	}
	full := []Schema{kernel, {Definition: def, Files: bundle.Migrations}}
	if err := db.Migrate(ctx, full); err != nil {
		t.Fatal(err)
	}
	if _, err := db.writer.Exec("INSERT INTO module_states(module,state,revision,updated_at) VALUES('lights','disabled',1,1)"); err != nil {
		t.Fatal(err)
	}
	checksum := func(value string) {
		t.Helper()
		if _, err := db.writer.Exec("UPDATE platform_migrations SET checksum=? WHERE module='lights' AND version=1", value); err != nil {
			t.Fatal(err)
		}
	}
	archive := func() error {
		return db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error { return db.ArchiveSchema(ctx, tx, bundle) })
	}
	checksum("bad")
	if err := archive(); !errors.Is(err, ErrMigration) {
		t.Fatal("signed a bad ledger", err)
	}
	old := legacyDigest(strings.ReplaceAll(createLights, "\n", "\r\n"))
	checksum(old)
	if err := archive(); err != nil {
		t.Fatal(err)
	}
	for _, schemas := range [][]Schema{{kernel}, full} {
		if err := db.Validate(ctx, schemas); err != nil {
			t.Fatal("offline check or reinstall failed", err)
		}
	}
	checksum(legacyDigest(createLights))
	if err := db.Validate(ctx, []Schema{kernel}); !errors.Is(err, ErrMigration) {
		t.Fatal("offline history must be exact", err)
	}
	checksum(old)
	if _, err := db.writer.Exec("UPDATE module_archives SET signature='bad' WHERE module='lights'"); err != nil {
		t.Fatal(err)
	}
	if err := db.Validate(ctx, []Schema{kernel}); !errors.Is(err, ErrMigration) {
		t.Fatal("accepted damaged archive", err)
	}
	if err := db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := db.ArchivedAt(ctx, tx, "lights", 1)
		return err
	}); !errors.Is(err, ErrMigration) {
		t.Fatal("accepted damaged archive during reactivation", err)
	}
}

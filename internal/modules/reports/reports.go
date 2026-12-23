// Package reports is a second sample module with a hard dependency on notes.
package reports

import (
	"context"
	"database/sql"
	"embed"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

//go:embed manifest.json
var manifest []byte

//go:embed migrations/*.sql
var files embed.FS

//go:embed page.json
var page []byte
var Bundle = module.Bundle{Manifest: manifest, Migrations: files, Page: page, Start: start, Settle: settle}

func start(ctx context.Context, tx *sql.Tx, space, id string) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO sample_reports(space_id,id) VALUES(?,?)", space, id)
	return err
}
func settle(ctx context.Context, tx *sql.Tx, space, id string) error {
	_, err := tx.ExecContext(ctx, "UPDATE sample_reports SET status='confirmed' WHERE space_id=? AND id=?", space, id)
	return err
}

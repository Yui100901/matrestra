// Package notes is a synthetic receipt-backed operation for installation tests.
package notes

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
var Bundle = module.Bundle{Manifest: manifest, Migrations: files, Page: page, Objects: &objects, Start: start, Settle: settle, BeforeResume: expireReviews}

func start(ctx context.Context, tx *sql.Tx, space, id string) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO sample_notes(space_id,id) VALUES(?,?)", space, id)
	return err
}
func settle(ctx context.Context, tx *sql.Tx, space, id string) error {
	_, err := tx.ExecContext(ctx, "UPDATE sample_notes SET received=1 WHERE space_id=? AND id=?", space, id)
	return err
}

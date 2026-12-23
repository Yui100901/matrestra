// Package vault owns versioned sealed credentials and their consumer references.
package vault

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

var Bundle = module.Bundle{Manifest: manifest, Migrations: files, Page: page, BeforeResume: pauseRestored}

func pauseRestored(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, "UPDATE vault_credentials SET state='paused',revision=revision+1 WHERE state='active'")
	return err
}

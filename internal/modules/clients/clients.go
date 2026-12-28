// Package clients owns control applications and their delegated rights.
package clients

import (
	"context"
	"database/sql"
	"embed"
	"time"

	"github.com/Yui100901/matrestra/internal/platform/module"
)

//go:embed manifest.json
var manifest []byte

//go:embed page.json
var page []byte

//go:embed migrations/*.sql
var files embed.FS

func clear(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM client_bookmarks"); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM client_consents"); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "DELETE FROM client_sessions")
	return err
}

// Restoring an earlier database must never revive a revoked grant or key.
func restore(ctx context.Context, tx *sql.Tx) error {
	if err := clear(ctx, tx); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE client_apps SET enabled=0,revision=revision+1,secret_hash=NULL"); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "UPDATE client_grants SET revoked_at=? WHERE revoked_at=0", time.Now().UnixMilli())
	return err
}

var Bundle = module.Bundle{Space: &spaceHooks, Manifest: manifest, Page: page, Migrations: files, OnDisable: clear, BeforeResume: restore}

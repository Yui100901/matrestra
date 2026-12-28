// Package actions owns immutable device intents and per-device reconciliation.
package actions

import (
	"context"
	"database/sql"
	"embed"

	"github.com/Yui100901/matrestra/internal/modules/actions/app"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

//go:embed manifest.json
var manifest []byte

//go:embed page.json
var page []byte

//go:embed migrations/*.sql
var files embed.FS

func disable(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM action_previews"); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM action_dispatch"); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "UPDATE action_targets SET state='cancelled',reason='disabled' WHERE state='queued'")
	return err
}

func restore(ctx context.Context, tx *sql.Tx) error {
	if err := disable(ctx, tx); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "UPDATE action_targets SET state='unknown',reason='restored' WHERE state IN ('sent','received')")
	return err
}

var Bundle = module.Bundle{Space: &spaceHooks, Manifest: manifest, Migrations: files, Page: page, OnDisable: disable, BeforeResume: restore,
	Objects: &module.ObjectProvider{ScopeOnly: true, Read: "actions.read", Source: "nodes", AuditOperations: app.AuditOperations}}

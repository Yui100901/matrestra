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

func clearDispatch(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM action_previews"); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "DELETE FROM action_dispatch")
	return err
}

func disable(ctx context.Context, tx *sql.Tx) error {
	if err := clearDispatch(ctx, tx); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "UPDATE action_targets SET state='cancelled',reason='disabled' WHERE state='queued'")
	return err
}

func restore(ctx context.Context, tx *sql.Tx) error {
	if err := clearDispatch(ctx, tx); err != nil {
		return err
	}
	// A queued command could have been delivered after the snapshot. Preserve
	// the saved attempt count and require a finding instead of claiming cancellation.
	_, err := tx.ExecContext(ctx, "UPDATE action_targets SET state='unknown',reason='restored' WHERE state IN ('queued','sent','received')")
	return err
}

var Bundle = module.Bundle{Space: &spaceHooks, Manifest: manifest, Migrations: files, Page: page, OnDisable: disable, BeforeResume: restore,
	Objects: &module.ObjectProvider{ScopeOnly: true, Read: "actions.read", Source: "nodes", AuditOperations: app.AuditOperations}}

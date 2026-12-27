// Package events owns the device event journal, thresholds and subscriptions.
package events

import (
	"context"
	"database/sql"
	"embed"

	"github.com/Yui100901/matrestra/internal/platform/module"
)

//go:embed manifest.json
var manifest []byte

//go:embed page.json
var page []byte

//go:embed migrations/*.sql
var files embed.FS

func stop(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, "UPDATE event_windows SET enabled=0,next_at=0,revision=revision+1 WHERE enabled=1"); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "UPDATE event_subscriptions SET enabled=0,revision=revision+1 WHERE enabled=1")
	return err
}

var Bundle = module.Bundle{Manifest: manifest, Migrations: files, Page: page, DisableImpact: inspectStop, OnDisable: stop, BeforeResume: stop,
	Objects: &module.ObjectProvider{ScopeOnly: true, Read: "events.read", Source: "nodes"}}

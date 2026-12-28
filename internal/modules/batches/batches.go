// Package batches owns group previews, frozen executions and retry lineage.
package batches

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
	if _, err := tx.ExecContext(ctx, "DELETE FROM batch_previews"); err != nil {
		return err
	}
	// Mark every unfinished parent before leaving the transaction. Device
	// admission reads this same state even while the scheduler is disabled.
	_, err := tx.ExecContext(ctx, "UPDATE batch_runs SET state='stopping',due_at=0 WHERE state IN ('running','draining','paused')")
	return err
}

var Bundle = module.Bundle{Space: &spaceHooks, Manifest: manifest, Page: page, Migrations: files, OnDisable: stop, BeforeResume: stop}

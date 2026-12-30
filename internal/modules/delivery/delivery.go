// Package delivery owns the installation artifacts of the delivery module.
package delivery

import (
	"context"
	"database/sql"
	"embed"

	"github.com/Yui100901/matrestra/internal/modules/delivery/app"
	"github.com/Yui100901/matrestra/internal/modules/delivery/blob"
	"github.com/Yui100901/matrestra/internal/platform/module"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

//go:embed manifest.json
var manifest []byte

//go:embed migrations/*.sql
var files embed.FS

//go:embed page.json
var page []byte

// A restore must not revive a previously revoked external reporting token.
// Keep historical evidence, and require explicit rotation and resumption.
func suspendExternalJobs(ctx context.Context, tx *sql.Tx) error {
	if err := work.RemoveSchedule(ctx, tx, "delivery", "delivery.external"); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE delivery_external_cycles SET state='paused' WHERE state='waiting'`); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE delivery_external_jobs SET enabled=0,digest=NULL,next_due=0,wake_at=0,revision=revision+1
 WHERE enabled=1 OR digest IS NOT NULL`)
	return err
}

func beforeResume(ctx context.Context, tx *sql.Tx) error {
	if err := suspendExternalJobs(ctx, tx); err != nil {
		return err
	}
	return app.BeforeResume(ctx, tx)
}

var Bundle = module.Bundle{Space: &spaceHooks, Manifest: manifest, Migrations: files, Page: page,
	Snapshot:  &module.SnapshotFiles{Open: func([]byte) (module.SnapshotSource, error) { return blob.SnapshotFiles, nil }},
	OnDisable: suspendExternalJobs, BeforeResume: beforeResume,
	Objects: &module.ObjectProvider{ScopeOnly: true, Read: "delivery.read", Source: "projects"},
}

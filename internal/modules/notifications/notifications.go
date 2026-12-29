// Package notifications provides a personal inbox and opt-in mail transport.
package notifications

import (
	"embed"

	"github.com/Yui100901/matrestra/internal/modules/notifications/app"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

//go:embed manifest.json
var manifest []byte

//go:embed page.json
var page []byte

//go:embed migrations/*.sql
var migrations embed.FS

var Bundle = module.Bundle{Space: &spaceHooks, Manifest: manifest, Page: page, Migrations: migrations, OnDisable: app.Suspend, BeforeResume: app.BeforeResume}

// Package engine owns execution graph drafts, versions and runs.
package engine

import (
	"embed"

	"github.com/Yui100901/matrestra/internal/modules/engine/app"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

//go:embed manifest.json
var manifest []byte

//go:embed migrations/*.sql
var files embed.FS

//go:embed page.json
var page []byte

var Bundle = module.Bundle{Space: &spaceHooks, Manifest: manifest, Migrations: files, Page: page, BeforeResume: app.BeforeResume,
	Objects: &module.ObjectProvider{ScopeOnly: true, Read: "engine.read", List: app.Targets},
}

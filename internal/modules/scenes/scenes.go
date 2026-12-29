// Package scenes owns project templates, resource bindings and fixed operations.
package scenes

import (
	"embed"
	"github.com/Yui100901/matrestra/internal/modules/scenes/app"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

//go:embed manifest.json
var manifest []byte

//go:embed page.json
var page []byte

//go:embed migrations/*.sql
var files embed.FS

var Bundle = module.Bundle{Space: &spaceHooks, Manifest: manifest, Page: page, Migrations: files, BeforeResume: app.BeforeResume,
	Objects: &module.ObjectProvider{ScopeOnly: true, Read: "scenes.read", List: app.Targets}}

// Package catalog owns the catalog module's installation artifacts.
package catalog

import (
	"embed"
	"github.com/Yui100901/matrestra/internal/modules/catalog/app"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

//go:embed manifest.json
var manifest []byte

//go:embed migrations/*.sql
var files embed.FS

//go:embed page.json
var page []byte

var Bundle = module.Bundle{Manifest: manifest, Migrations: files, Page: page,
	Objects: &module.ObjectProvider{ScopeOnly: true, Read: "catalog.read", List: app.Targets},
}

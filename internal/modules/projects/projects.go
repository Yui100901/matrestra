// Package projects owns the installation artifacts of the projects module.
package projects

import (
	"embed"

	"github.com/Yui100901/matrestra/internal/modules/projects/app"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

//go:embed manifest.json
var manifest []byte

//go:embed migrations/*.sql
var files embed.FS

//go:embed page.json
var page []byte

var Bundle = module.Bundle{Manifest: manifest, Migrations: files, Page: page,
	Objects: &module.ObjectProvider{ScopeOnly: true, Read: "projects.read", List: app.Targets},
}

// Package licenses owns the licenses module's installation artifacts.
package licenses

import (
	"embed"

	"github.com/Yui100901/matrestra/internal/modules/licenses/app"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

//go:embed manifest.json
var manifest []byte

//go:embed migrations/*.sql
var files embed.FS

//go:embed page.json
var page []byte

var Bundle = module.Bundle{Manifest: manifest, Migrations: files, Page: page,

	BeforeResume: app.BeforeResume, OnDisable: app.ClearSeats,
	Objects: &module.ObjectProvider{ScopeOnly: true, Read: "licenses.read", Source: "products"},
}

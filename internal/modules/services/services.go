// Package services owns the installation artifacts of the services module.
package services

import (
	"embed"

	"github.com/Yui100901/matrestra/internal/modules/services/app"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

//go:embed manifest.json
var manifest []byte

//go:embed migrations/*.sql
var files embed.FS

//go:embed page.json
var page []byte

var Bundle = module.Bundle{Space: &spaceHooks, Manifest: manifest, Migrations: files, Page: page,
	BeforeResume: app.BeforeResume,
	Objects:      &module.ObjectProvider{ScopeOnly: true, Read: "services.read", List: app.Targets},
}

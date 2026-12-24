// Package telemetry records device facts independently of automation,
// project bindings and optional human notifications.
package telemetry

import (
	"embed"

	"github.com/Yui100901/matrestra/internal/platform/module"
)

//go:embed manifest.json
var manifest []byte

//go:embed migrations/*.sql
var files embed.FS

//go:embed page.json
var page []byte

var Bundle = module.Bundle{Manifest: manifest, Migrations: files, Page: page,
	Objects: &module.ObjectProvider{ScopeOnly: true, Read: "telemetry.read", Source: "nodes"},
}

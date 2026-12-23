// Package platform supplies the always-installed kernel.
package platform

import (
	"embed"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

//go:embed manifest.json
var Manifest []byte

//go:embed migrations/*.sql
var Migrations embed.FS

var Bundle = module.Bundle{Manifest: Manifest, Migrations: Migrations}

// Package clients owns control applications and their delegated rights.
package clients

import (
	"embed"

	"github.com/Yui100901/matrestra/internal/platform/module"
)

//go:embed manifest.json
var manifest []byte

//go:embed page.json
var page []byte

//go:embed migrations/*.sql
var files embed.FS

var Bundle = module.Bundle{Manifest: manifest, Page: page, Migrations: files}

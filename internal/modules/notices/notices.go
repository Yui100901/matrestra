// Package notices is a local-only inbox. Sources are optional providers.
package notices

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
var Bundle = module.Bundle{Manifest: manifest, Migrations: files, Page: page,
	Objects: &module.ObjectProvider{ScopeOnly: true, Read: "notices.read", Source: "nodes"}}

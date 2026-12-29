// Package ssh owns the installation artifacts of the ssh module.
package ssh

import (
	"embed"

	"github.com/Yui100901/matrestra/internal/modules/ssh/app"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

//go:embed manifest.json
var manifest []byte

//go:embed migrations/*.sql
var files embed.FS

//go:embed page.json
var page []byte

var Bundle = module.Bundle{Manifest: manifest, Migrations: files, Page: page,
	BeforeResume: app.BeforeResume,
	Space:        &app.SpaceHooks,
	Objects:      &module.ObjectProvider{ScopeOnly: true, Read: "ssh.read", Source: "nodes"},
}

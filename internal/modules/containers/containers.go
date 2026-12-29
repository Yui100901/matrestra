// Package containers owns the opt-in installation artifacts.
package containers

import (
	"embed"

	"github.com/Yui100901/matrestra/internal/modules/containers/app"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

//go:embed manifest.json
var manifest []byte

//go:embed migrations/*.sql
var migrations embed.FS

//go:embed page.json
var page []byte

var Bundle = module.Bundle{Space: &spaceHooks, Manifest: manifest, Migrations: migrations, Page: page,
	Snapshot:     &module.SnapshotFiles{KeyPurpose: app.KeyPurpose, Open: app.ImageSnapshotSource},
	BeforeResume: app.BeforeResume,
	Objects:      &module.ObjectProvider{ScopeOnly: true, Read: "containers.read", Source: "projects"},
}

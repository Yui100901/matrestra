// Package nodes owns the nodes module's installation artifacts.
package nodes

import (
	"embed"
	"github.com/Yui100901/matrestra/internal/modules/nodes/app"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

//go:embed manifest.json
var manifest []byte

//go:embed migrations/*.sql
var files embed.FS

//go:embed page.json
var page []byte

var Bundle = module.Bundle{Space: &spaceHooks, Retainable: true, Manifest: manifest, Migrations: files, Page: page,
	BeforeResume: expireRestoredTargets, BeforeReinstall: expireRestoredTargets,
	Objects: &module.ObjectProvider{ScopeOnly: true, Read: "nodes.read", List: app.Targets},
}

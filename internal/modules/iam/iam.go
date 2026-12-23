// Package iam owns principals, memberships and authorization.
package iam

import (
	"embed"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

//go:embed manifest.json
var Manifest []byte

//go:embed migrations/*.sql
var migrations embed.FS

var Bundle = module.Bundle{Manifest: Manifest, Migrations: migrations}

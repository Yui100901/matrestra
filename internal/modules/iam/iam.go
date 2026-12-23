// Package iam owns principals, memberships and authorization.
package iam

import (
	_ "embed"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

//go:embed manifest.json
var Manifest []byte

var Bundle = module.Bundle{Manifest: Manifest}

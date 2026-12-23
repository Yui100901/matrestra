// Package https owns the stateless device listener. Receipts and identity
// state live in the authenticated exchange, never in the transport.
package https

import (
	_ "embed"

	"github.com/Yui100901/matrestra/internal/platform/module"
)

//go:embed manifest.json
var manifest []byte

//go:embed page.json
var page []byte

var Bundle = module.Bundle{Manifest: manifest, Page: page}

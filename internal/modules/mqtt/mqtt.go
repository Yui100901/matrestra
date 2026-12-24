// Package mqtt registers the stateless MQTT 5 broker adapter.
package mqtt

import (
	_ "embed"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

//go:embed manifest.json
var manifest []byte

//go:embed page.json
var page []byte

var Bundle = module.Bundle{Manifest: manifest, Page: page}

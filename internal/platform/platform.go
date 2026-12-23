// Package platform supplies the always-installed kernel.
package platform

import _ "embed"

//go:embed manifest.json
var Manifest []byte

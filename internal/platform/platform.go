// Package platform supplies the always-installed kernel.
package platform

import "embed"

//go:embed manifest.json
var Manifest []byte

//go:embed migrations/*.sql
var Migrations embed.FS

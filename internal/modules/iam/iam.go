// Package iam owns principals, memberships and authorization.
package iam

import _ "embed"

//go:embed manifest.json
var Manifest []byte

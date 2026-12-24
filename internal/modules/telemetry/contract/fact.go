// Package contract exposes committed observations to optional consumers.
package contract

import "github.com/Yui100901/matrestra/api"

type Fact struct {
	Space   string
	Node    api.Node
	Reading api.Reading
}

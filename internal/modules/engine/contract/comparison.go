package contract

import "github.com/Yui100901/matrestra/api"

// Comparison only accepts expected public input values. The caller never
// receives stored run parameters, port defaults or credentials.
type Comparison struct {
	RunID, Repository, Parent string
	Ports                     []api.GraphPort
	Expected                  []api.GraphValue
}
type Observation struct {
	Graph       api.GraphRef
	InputDigest string
	Matched     bool
}

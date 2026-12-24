package contract

import "github.com/Yui100901/matrestra/api"

// Pinned identifies an already authorized project invocation. This contract
// is internal only. No management request accepts a binding or a source.
type Pinned struct {
	Invocation, Cause, Parent, Source, Entry string
	Graph                                    api.GraphRef
}

type End struct {
	Node   string
	Values []api.GraphValue
}
type PinnedResult struct {
	Run  api.GraphRun
	Ends []End
}

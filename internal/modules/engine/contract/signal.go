package contract

import "github.com/Yui100901/matrestra/api"

// Signal is supplied exclusively by an authenticated in-process provider.
// Which channel it belongs to is fixed by the host adapter, not the payload.
type Signal struct {
	Rule              api.RuleRef
	Space, ID, Issuer string
	At                int64
	Inputs            []api.GraphValue
}

// Sample carries the provider's decision. The graph never re-evaluates
// thresholds or accepts retained history as an actionable observation.
type Sample struct {
	Signal
	Resource         api.ProjectUse
	Event, Quality   string
	Replay, Retained bool
}

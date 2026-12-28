package wire

import "github.com/Yui100901/matrestra/api"

// A frame carries complete lines, an empty heartbeat, or a final receipt.
// Only the latter plus a successful SSH exit can confirm an outcome.
type SessionFrame struct {
	Output string         `json:"output,omitempty"`
	Stderr string         `json:"stderr,omitempty"`
	Result *api.OpsResult `json:"result,omitempty"`
}

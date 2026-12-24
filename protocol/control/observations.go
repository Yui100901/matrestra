package control

import "encoding/json"

// Property identifies a role slot, never hardware. Missing samples have
// quality "missing", stale true, sampledAt zero and no value.
type Property struct {
	Role      string          `json:"role"`
	Index     int             `json:"index"`
	Field     string          `json:"field"`
	Value     json.RawMessage `json:"value,omitempty"`
	Quality   string          `json:"quality"`
	SampledAt int64           `json:"sampledAt"`
	Stale     bool            `json:"stale"`
}
type Properties struct {
	InstanceID string     `json:"instanceId"`
	Properties []Property `json:"properties"`
}

// Event is a notification only. An event grant never confers permission to
// read the property value, original device payload or invocation results.
type Event struct {
	Role      string `json:"role"`
	Index     int    `json:"index"`
	Field     string `json:"field"`
	Kind      string `json:"kind"`
	At        int64  `json:"at"`
	SampledAt int64  `json:"sampledAt"`
	Stale     bool   `json:"stale"`
}

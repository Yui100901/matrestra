package api

// ValueJSON is schema-checked JSON text. Numeric zero and false retain their
// types and are distinct from an absent observation.
type Reading struct {
	ID          string `json:"id"`
	Cursor      int64  `json:"cursor"`
	TypeID      string `json:"typeId"`
	Capability  int64  `json:"capability"`
	Key         string `json:"key"`
	Kind        string `json:"kind"`
	ValueJSON   string `json:"valueJson"`
	SampledAt   int64  `json:"sampledAt"`
	ReceivedAt  int64  `json:"receivedAt"`
	FreshUntil  int64  `json:"freshUntil"`
	Quality     string `json:"quality"`
	Generation  int64  `json:"generation"`
	Sequence    int64  `json:"sequence"`
	Disposition string `json:"disposition"`
	Reason      string `json:"reason"`
	Stale       bool   `json:"stale"`
}

type DesiredValue struct {
	ValueJSON   string `json:"valueJson"`
	Revision    int64  `json:"revision"`
	RequestedAt int64  `json:"requestedAt"`
	Confirmed   bool   `json:"confirmed"`
}

type PropertyState struct {
	Field   FieldSpec     `json:"field"`
	Actual  *Reading      `json:"actual,omitempty"`
	Desired *DesiredValue `json:"desired,omitempty"`
}
type PropertyView struct {
	Node             Node            `json:"node"`
	Properties       []PropertyState `json:"properties"`
	WaitingForReport bool            `json:"waitingForReport,omitempty"`
}
type ObservationsQuery struct {
	NodeID string `json:"nodeId"`
	Key    string `json:"key"`
	Before int64  `json:"before"`
}
type ObservationPage struct {
	Items []Reading `json:"items"`
	Next  int64     `json:"next"`
}

type Desire struct {
	NodeID       string `json:"nodeId"`
	NodeRevision int64  `json:"nodeRevision"`
	Key          string `json:"key"`
	Revision     int64  `json:"revision"`
	ValueJSON    string `json:"valueJson"`
}

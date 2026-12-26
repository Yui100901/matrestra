package api

type ActionIntent struct {
	NodeID         string `json:"nodeId"`
	NodeRevision   int64  `json:"nodeRevision"`
	Capability     int64  `json:"capability"`
	Action         string `json:"action"`
	InputsJSON     string `json:"inputsJson"`
	EndpointID     string `json:"endpointId"`
	TimeoutSeconds int64  `json:"timeoutSeconds"`
}
type ActionPreview struct {
	ID         string       `json:"id"`
	Intent     ActionIntent `json:"intent"`
	NodeName   string       `json:"nodeName"`
	Channel    string       `json:"channel"`
	Route      string       `json:"route"`
	Generation int64        `json:"generation"`
	Confirm    string       `json:"confirm"`
	Risk       string       `json:"risk"`
	Licensed   bool         `json:"licensed"`
	ExpiresAt  int64        `json:"expiresAt"`
}
type ActionReview struct {
	PreviewID string `json:"previewId"`
	Proof     Proof  `json:"proof"`
}
type ApplyAction struct {
	PreviewID string `json:"previewId"`
	Token     string `json:"token"`
}
type ActionRef struct {
	ID string `json:"id"`
}
type ActionQuery struct {
	NodeID    string `json:"nodeId"`
	Before    int64  `json:"before"`
	ReadingID string `json:"readingId,omitempty"`
}

// Total counts authorized manual cases matching the filter across all pages.
type ActionTaskPage struct {
	Items []TaskSummary `json:"items"`
	More  bool          `json:"more"`
	Total int           `json:"total"`
}

type ActionPage struct {
	Items []DeviceAction `json:"items"`
	Next  int64          `json:"next"`
}

// ActionReceipts is a passive profile projection. Command inputs, outputs,
// proof, operator details and parent identifiers stay in their own workflows.
type ActionReceipts struct {
	NodeID string          `json:"nodeId"`
	Items  []ActionReceipt `json:"items"`
}
type ActionReceipt struct {
	ID        string `json:"id"`
	Action    string `json:"action"`
	Source    string `json:"source"`
	State     string `json:"state"`
	Stage     string `json:"stage"`
	At        int64  `json:"at"`
	Confirmed bool   `json:"confirmed"`
	Checked   bool   `json:"checked"`
}
type DeviceAction struct {
	ID           string        `json:"id"`
	Cursor       int64         `json:"cursor"`
	Preview      ActionPreview `json:"preview"`
	Source       string        `json:"source"`
	Parent       string        `json:"parent"`
	Actor        string        `json:"actor"`
	State        string        `json:"state"`
	Reason       string        `json:"reason"`
	AcceptedAt   int64         `json:"acceptedAt"`
	Deadline     int64         `json:"deadline"`
	Attempt      string        `json:"attempt"`
	Attempts     int           `json:"attempts"`
	SentAt       int64         `json:"sentAt"`
	ReceivedAt   int64         `json:"receivedAt"`
	FinishedAt   int64         `json:"finishedAt"`
	OutputsJSON  string        `json:"outputsJson"`
	Confirmation string        `json:"confirmation"`
	ConfirmedAt  int64         `json:"confirmedAt"`
	ReadingID    string        `json:"readingId"`
	LateOutcome  string        `json:"lateOutcome"`
	LateAt       int64         `json:"lateAt"`
	CheckedBy    string        `json:"checkedBy"`
	CheckedAt    int64         `json:"checkedAt"`
	Finding      string        `json:"finding"`
}
type ActionCheck struct {
	ID      string `json:"id"`
	Finding string `json:"finding"`
	Proof   Proof  `json:"proof,omitempty"`
}
type ApplyCheck struct {
	ID      string `json:"id"`
	Finding string `json:"finding"`
	Token   string `json:"token"`
}
type ActionRoute struct {
	ID      string   `json:"id"`
	Label   string   `json:"label"`
	Actions []string `json:"actions"`
}
type ActionNode struct {
	Node       Node          `json:"node"`
	Actions    []ActionSpec  `json:"actions"`
	Routes     []ActionRoute `json:"routes"`
	Online     bool          `json:"online"`
	Generation int64         `json:"generation"`
	Channel    string        `json:"channel"`
}

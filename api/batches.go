package api

type BatchRoute struct {
	NodeID     string `json:"nodeId"`
	EndpointID string `json:"endpointId"`
}

type BatchIntent struct {
	SnapshotID     string       `json:"snapshotId"`
	Action         string       `json:"action"`
	InputsJSON     string       `json:"inputsJson"`
	TimeoutSeconds int64        `json:"timeoutSeconds"`
	BatchSize      int64        `json:"batchSize"`
	FailureLimit   int64        `json:"failureLimit"`
	PauseBetween   bool         `json:"pauseBetween"`
	Routes         []BatchRoute `json:"routes"`
}

type BatchChoice struct {
	PreviewID string   `json:"previewId"`
	Exclude   []string `json:"exclude"`
}

type BatchReview struct {
	Choice BatchChoice `json:"choice"`
	Proof  Proof       `json:"proof,omitempty"`
}

type BatchApply struct {
	Choice BatchChoice `json:"choice"`
	Token  string      `json:"token"`
}

type BatchRef struct {
	ID string `json:"id"`
}

type BatchControl struct {
	ID       string `json:"id"`
	Revision int64  `json:"revision"`
	Action   string `json:"action"`
}

type BatchQuery struct {
	Keyword string `json:"keyword,omitempty"`
	State   string `json:"state,omitempty"`
	Before  int64  `json:"before"`
	GroupID string `json:"groupId"`
}

type BatchPage struct {
	Items []BatchSummary `json:"items"`
	Next  int64          `json:"next"`
}

type BatchCounts struct {
	Total     int64 `json:"total"`
	Waiting   int64 `json:"waiting"`
	InFlight  int64 `json:"inFlight"`
	Succeeded int64 `json:"succeeded"`
	Failed    int64 `json:"failed"`
	Skipped   int64 `json:"skipped"`
	Unknown   int64 `json:"unknown"`
	Retryable int64 `json:"retryable"`
}

// BatchParameter is a display hint from the frozen plans. Text values stay
// in the authorized detail and heterogeneous units are never inferred.
type BatchParameter struct {
	Key   string `json:"key"`
	Value string `json:"value"`
	Unit  string `json:"unit"`
	Mixed bool   `json:"mixed"`
}

type BatchProgress struct {
	Action      string           `json:"action"`
	Parameters  []BatchParameter `json:"parameters,omitempty"`
	CurrentWave int64            `json:"currentWave"`
	Waves       int64            `json:"waves"`
	Counts      BatchCounts      `json:"counts"`
	Reconciled  int64            `json:"reconciled,omitempty"`
}

type BatchSummary struct {
	FrozenAt      int64            `json:"frozenAt,omitempty"`
	ApprovedAt    int64            `json:"approvedAt,omitempty"`
	Parameters    []BatchParameter `json:"parameters,omitempty"`
	ID            string           `json:"id"`
	Cursor        int64            `json:"cursor"`
	Revision      int64            `json:"revision"`
	GroupID       string           `json:"groupId"`
	GroupName     string           `json:"groupName"`
	GroupRevision int64            `json:"groupRevision"`
	SnapshotID    string           `json:"snapshotId"`
	Action        string           `json:"action"`
	State         string           `json:"state"`
	Reason        string           `json:"reason"`
	Owner         string           `json:"owner"`
	CurrentWave   int64            `json:"currentWave"`
	Waves         int64            `json:"waves"`
	RetryOf       string           `json:"retryOf"`
	AcceptedAt    int64            `json:"acceptedAt"`
	FinishedAt    int64            `json:"finishedAt"`
	Counts        BatchCounts      `json:"counts"`
	Reconciled    int64            `json:"reconciled,omitempty"`
}

type BatchItem struct {
	NodeID       string `json:"nodeId"`
	NodeName     string `json:"nodeName"`
	Kind         string `json:"kind"`
	SceneRole    string `json:"sceneRole"`
	NodeRevision int64  `json:"nodeRevision"`
	Capability   int64  `json:"capability"`
	Generation   int64  `json:"generation"`
	Channel      string `json:"channel"`
	Route        string `json:"route"`
	Risk         string `json:"risk"`
	Licensed     bool   `json:"licensed"`
	RetrySafe    bool   `json:"retrySafe"`
	Wave         int64  `json:"wave"`
	OperationID  string `json:"operationId"`
	State        string `json:"state"`
	Reason       string `json:"reason"`
	Deadline     int64  `json:"deadline"`
	Attempts     int64  `json:"attempts"`
	SentAt       int64  `json:"sentAt"`
	ReceivedAt   int64  `json:"receivedAt"`
	FinishedAt   int64  `json:"finishedAt"`
	Confirmation string `json:"confirmation"`
	ConfirmedAt  int64  `json:"confirmedAt,omitempty"`
	ReadingID    string `json:"readingId,omitempty"`
	LateAt       int64  `json:"lateAt,omitempty"`
	LateOutcome  string `json:"lateOutcome"`
	Finding      string `json:"finding"`
	RetryOf      string `json:"retryOf"`
	RetriedBy    string `json:"retriedBy"`
	Retryable    bool   `json:"retryable"`
}

type Batch struct {
	Summary   BatchSummary `json:"summary"`
	Intent    BatchIntent  `json:"intent"`
	Items     []BatchItem  `json:"items"`
	ExpiresAt int64        `json:"expiresAt"`
}

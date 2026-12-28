package api

// A transfer has a single frozen tag and destination. Reuse RequestID across
// a set of items to group receipts. Registry credentials are never API input.
type ImageTransferPlan struct {
	RequestID    string          `json:"requestId"`
	Source       ContainerTarget `json:"source"`
	SourcePolicy int64           `json:"sourcePolicy"`
	Target       ContainerTarget `json:"target"`
	TargetPolicy int64           `json:"targetPolicy"`
	Tag          string          `json:"tag"`
	TargetTag    string          `json:"targetTag"`
	ToRegistry   bool            `json:"toRegistry"`
	Replace      bool            `json:"replace"`
}

type ImageTransferReceipt struct {
	Source           ContainerTarget `json:"source"`
	SourceRepository string          `json:"sourceRepository"`
	TargetRepository string          `json:"targetRepository"`
	TargetTag        string          `json:"targetTag"`
	Platform         string          `json:"platform"`
	Previous         string          `json:"previous"`
	Replace          bool            `json:"replace"`
	Attempt          int             `json:"attempt"`
	RetryOf          string          `json:"retryOf,omitempty"`
}

type ImageTransferHistory struct {
	Items []ContainerOperation `json:"items"`
	More  bool                 `json:"more"`
}

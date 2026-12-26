package api

// ReviewTask locates an actionable request. Plans, secrets, approval evidence
// and actual decisions remain in the originating module.
type ReviewTask struct {
	ID         string `json:"id"`
	Object     string `json:"object"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	CreatedAt  int64  `json:"createdAt"`
	ExpiresAt  int64  `json:"expiresAt"`
	CanApprove bool   `json:"canApprove"`
	CanReject  bool   `json:"canReject"`
}

type ReviewQuery struct {
	Before      int64  `json:"before"`
	ID          string `json:"id"`
	SummaryOnly bool   `json:"summaryOnly"`
}

type ReviewPage struct {
	Items []ReviewTask `json:"items"`
	Total int          `json:"total"`
	More  bool         `json:"more"`
}

package api

// Before is an existing run ID in the same readable graph. The server resolves
// the timestamp and tie breaker so equal timestamps remain pageable.
type GraphHistoryFilter struct {
	ID      string `json:"id"`
	Version int64  `json:"version,omitempty"`
	Before  string `json:"before,omitempty"`
	Status  string `json:"status,omitempty"`
	Search  string `json:"search,omitempty"`
	Parent  string `json:"parent,omitempty"`
}

type GraphHistoryPage struct {
	Items []GraphRun `json:"items"`
	More  bool       `json:"more"`
}

type GraphServiceQuery struct {
	ProjectID string   `json:"projectId"`
	TargetID  string   `json:"targetId,omitempty"`
	TargetIDs []string `json:"targetIds,omitempty"`
}

type GraphServiceLink struct {
	// Batch results identify only the supplied targets. Version and name
	// describe the published definition, or an editable draft if unpublished.
	TargetID  string `json:"targetId,omitempty"`
	Name      string `json:"name,omitempty"`
	Version   int64  `json:"version,omitempty"`
	GraphID   string `json:"graphId"`
	Draft     bool   `json:"draft"`
	Published bool   `json:"published"`
}
